package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const httpListenerTimeout = 5 * time.Second

// Запись событий аудита в файл
type FileListener struct {
	mu   sync.Mutex
	path string
}

func NewFileListener(path string) *FileListener {
	return &FileListener{path: path}
}

func (f *FileListener) Notify(_ context.Context, e Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("cannot marshal audit event: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("cannot create directories for path %s: %w", dir, err)
	}

	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("cannot open audit file %s: %w", f.path, err)
	}
	defer file.Close()

	if _, err := file.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("cannot write audit event to file %s: %w", f.path, err)
	}

	return nil
}

// Отправка событий аудита по заданному адресу
type HTTPListener struct {
	url    string
	client *http.Client
}

func NewHTTPListener(url string) *HTTPListener {
	return &HTTPListener{
		url:    url,
		client: &http.Client{Timeout: httpListenerTimeout},
	}
}

func (h *HTTPListener) Notify(ctx context.Context, e Event) error {
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("cannot marshal audit event: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("cannot create audit request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot send audit request to %s: %w", h.url, err)
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("audit endpoint %s returned status %d", h.url, resp.StatusCode)
	}

	return nil
}
