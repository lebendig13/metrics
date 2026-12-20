package audit

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileListener_Notify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "audit.txt")

	listener := NewFileListener(path)

	first := Event{Ts: 1, Metrics: []string{"Alloc", "Frees"}, IPAddress: "192.168.0.42"}
	second := Event{Ts: 2, Metrics: []string{"PollCount"}, IPAddress: "10.0.0.1"}

	require.NoError(t, listener.Notify(context.Background(), first))
	require.NoError(t, listener.Notify(context.Background(), second))

	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	require.NoError(t, scanner.Err())
	require.Len(t, lines, 2, "each notification must be written on its own line")

	var gotFirst Event
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &gotFirst))
	assert.Equal(t, first, gotFirst)

	var gotSecond Event
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &gotSecond))
	assert.Equal(t, second, gotSecond)

	assert.JSONEq(t,
		`{"ts":1,"metrics":["Alloc","Frees"],"ip_address":"192.168.0.42"}`,
		lines[0],
	)
}

func TestFileListener_Notify_Concurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.txt")
	listener := NewFileListener(path)

	const goroutines = 20
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			assert.NoError(t, listener.Notify(context.Background(), Event{Ts: 1, Metrics: []string{"Alloc"}}))
		}()
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	lines := 0
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		lines++
		var e Event
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &e), "each line must be valid JSON")
	}
	assert.Equal(t, goroutines, lines)
}

func TestHTTPListener_Notify(t *testing.T) {
	var (
		gotMethod      string
		gotContentType string
		gotBody        []byte
	)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		gotBody = body
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	listener := NewHTTPListener(ts.URL)
	event := Event{Ts: 12345678, Metrics: []string{"Alloc", "Frees"}, IPAddress: "192.168.0.42"}

	require.NoError(t, listener.Notify(context.Background(), event))

	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "application/json", gotContentType)

	var gotEvent Event
	require.NoError(t, json.Unmarshal(gotBody, &gotEvent))
	assert.Equal(t, event, gotEvent)
}

func TestHTTPListener_Notify_ErrorStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	listener := NewHTTPListener(ts.URL)
	err := listener.Notify(context.Background(), Event{Ts: 1})
	assert.Error(t, err)
}

func TestHTTPListener_Notify_BadURL(t *testing.T) {
	listener := NewHTTPListener("http://127.0.0.1:0/audit")
	err := listener.Notify(context.Background(), Event{Ts: 1})
	assert.Error(t, err)
}

type spyListener struct {
	mu     sync.Mutex
	events []Event
	err    error
}

func (s *spyListener) Notify(_ context.Context, e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, e)
	return s.err
}

func (s *spyListener) got() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.events...)
}

func TestNotifier_Notify_MultipleListeners(t *testing.T) {
	failing := &spyListener{err: errors.New("boom")}
	ok := &spyListener{}

	notifier := NewNotifier()
	notifier.Subscribe(failing)
	notifier.Subscribe(ok)

	event := Event{Ts: 1, Metrics: []string{"Alloc"}, IPAddress: "127.0.0.1"}
	notifier.Notify(context.Background(), event)

	assert.Equal(t, []Event{event}, failing.got())
	assert.Equal(t, []Event{event}, ok.got(), "error in one listener must not block others")
}

func TestNotifier_Enabled(t *testing.T) {
	var nilNotifier *Notifier
	assert.False(t, nilNotifier.Enabled())
	nilNotifier.Notify(context.Background(), Event{Ts: 1}) // не должно паниковать

	notifier := NewNotifier()
	assert.False(t, notifier.Enabled())

	notifier.Subscribe(&spyListener{})
	assert.True(t, notifier.Enabled())
}
