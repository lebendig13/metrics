package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/lebendig13/metrics/internal/audit"
	"github.com/lebendig13/metrics/internal/config"
	"github.com/lebendig13/metrics/internal/logger"
	"github.com/lebendig13/metrics/internal/mocks"
	models "github.com/lebendig13/metrics/internal/model"
	"github.com/lebendig13/metrics/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Настройка логгера для тестов сделана по подсказке ИИ
func TestMain(m *testing.M) {
	// Настраиваем логгер один раз перед запуском всех тестов в пакете
	_ = logger.Initialize("info")

	// Запускаем тесты и выходим с корректным кодом
	os.Exit(m.Run())
}

func TestUpdateMetricHandler(t *testing.T) {
	ctx := context.Background()
	configP := config.ServerConfig{}

	memStorage, err := repository.NewMemStorage(ctx, &configP)
	require.NoError(t, err)
	server := NewServer(memStorage, &config.ServerConfig{}, nil)
	router := MetricsRouter(server)
	testServer := httptest.NewServer(router)
	defer testServer.Close()

	type want struct {
		code        int
		contentType string
	}
	tests := []struct {
		name   string
		method string
		path   string
		want   want
	}{
		{
			name:   "success",
			method: http.MethodPost,
			path:   "/update/counter/PollCount/1",
			want: want{
				code:        http.StatusOK,
				contentType: "text/plain; charset=utf-8",
			},
		},
		{
			name:   "method not allowed",
			method: http.MethodGet,
			path:   "/update/counter/PollCount/1",
			want: want{
				code: http.StatusMethodNotAllowed,
			},
		},
		{
			name:   "no metric",
			method: http.MethodPost,
			path:   "/update//",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "bad type",
			method: http.MethodPost,
			path:   "/update/unknown_type/PollCount/1",
			want: want{
				code: http.StatusBadRequest,
			},
		},
		{
			name:   "no metric type",
			method: http.MethodPost,
			path:   "/update/counter",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "empty metric name",
			method: http.MethodPost,
			path:   "/update/counter/",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "invalid path",
			method: http.MethodPost,
			path:   "/update/counter/PollCount/1/test/1/1",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "empty value",
			method: http.MethodPost,
			path:   "/update/counter/PollCount/",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "bad counter value",
			method: http.MethodPost,
			path:   "/update/counter/PollCount/test",
			want: want{
				code: http.StatusBadRequest,
			},
		},
		{
			name:   "bad gauge value",
			method: http.MethodPost,
			path:   "/update/gauge/Alloc/test",
			want: want{
				code: http.StatusBadRequest,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, nil)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)

			res := w.Result()
			assert.Equal(t, test.want.code, res.StatusCode)
			defer res.Body.Close()

			if test.want.code == http.StatusOK {
				assert.Equal(t, test.want.contentType, res.Header.Get("Content-Type"))
			}
		})
	}
}

func TestGetMetricHandler(t *testing.T) {
	ctx := context.Background()
	configP := config.ServerConfig{}

	memStorage, err := repository.NewMemStorage(ctx, &configP)
	require.NoError(t, err)
	dvalue := int64(1)
	vvalue := 0.1
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "PollCount", MType: models.Counter, Delta: &dvalue})
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "Alloc", MType: models.Gauge, Value: &vvalue})
	server := NewServer(memStorage, &config.ServerConfig{}, nil)
	ts := httptest.NewServer(MetricsRouter(server))
	defer ts.Close()

	type want struct {
		code        int
		contentType string
		body        string
	}
	tests := []struct {
		name   string
		method string
		path   string
		want   want
	}{
		{
			name:   "success",
			method: http.MethodGet,
			path:   "/value/counter/PollCount",
			want: want{
				code:        http.StatusOK,
				contentType: "text/plain; charset=utf-8",
				body:        "1",
			},
		},
		{
			name:   "unknown metric type",
			method: http.MethodGet,
			path:   "/value/counter_test/PollCount",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "unknown metric name",
			method: http.MethodGet,
			path:   "/value/counter/PollCount_test",
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "incorrect metric type",
			method: http.MethodGet,
			path:   "/value/gauge/PollCount",
			want: want{
				code: http.StatusNotFound,
			},
		},
	}
	for _, test := range tests {
		request, err := http.NewRequest(test.method, ts.URL+test.path, nil)
		require.NoError(t, err)

		resp, err := ts.Client().Do(request)
		require.NoError(t, err)

		assert.Equal(t, test.want.code, resp.StatusCode)

		if test.want.code == http.StatusOK {
			resBody, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, test.want.contentType, resp.Header.Get("Content-Type"))
			assert.Equal(t, test.want.body, string(resBody))
		}

		defer resp.Body.Close()
	}
}

func TestGetAllMetricsHandler(t *testing.T) {
	ctx := context.Background()
	configP := config.ServerConfig{}

	memStorage, err := repository.NewMemStorage(ctx, &configP)
	require.NoError(t, err)
	dvalue := int64(1)
	vvalue := 0.1
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "PollCount", MType: models.Counter, Delta: &dvalue})
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "Alloc", MType: models.Gauge, Value: &vvalue})
	server := NewServer(memStorage, &configP, nil)
	ts := httptest.NewServer(MetricsRouter(server))
	defer ts.Close()

	request, err := http.NewRequest(http.MethodGet, ts.URL, nil)
	require.NoError(t, err)

	resp, err := ts.Client().Do(request)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	resBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "text/html; charset=utf-8", resp.Header.Get("Content-Type"))
	wantBody := `<!DOCTYPE html>
	<html>
	<head><meta charset="utf-8"><title>Metrics</title></head>
	<body>
		<ul>
		
			<li>Alloc: 0.1000000000</li>
		
			<li>PollCount: 1</li>
		
		</ul>
	</body>
	</html>`
	assert.Equal(t, wantBody, string(resBody))
}

func TestUpdateMetricJSONHandler(t *testing.T) {
	ctx := context.Background()
	configP := config.ServerConfig{}

	memStorage, err := repository.NewMemStorage(ctx, &configP)
	require.NoError(t, err)
	server := NewServer(memStorage, &configP, nil)
	router := MetricsRouter(server)
	testServer := httptest.NewServer(router)
	defer testServer.Close()

	type want struct {
		code        int
		contentType string
	}
	tests := []struct {
		name   string
		method string
		body   string
		want   want
	}{
		{
			name:   "success",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"counter", "delta":1}`,
			want: want{
				code:        http.StatusOK,
				contentType: "application/json",
			},
		},
		{
			name:   "method not allowed",
			method: http.MethodGet,
			body:   `{"id":"PollCount", "type":"counter", "delta":1}`,
			want: want{
				code: http.StatusMethodNotAllowed,
			},
		},
		{
			name:   "no metric",
			method: http.MethodPost,
			body:   `{}`,
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "bad type",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"unknown_type", "delta":1}`,
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "no metric type",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "delta":1}`,
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "empty metric name",
			method: http.MethodPost,
			body:   `{"id":"", "type":"counter", "delta":1}`,
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "empty value",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"unknown_type"}`,
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "bad counter value",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"unknown_type", "delta":"test"}`,
			want: want{
				code: http.StatusBadRequest,
			},
		},
		{
			name:   "bad gauge value",
			method: http.MethodPost,
			body:   `{"id":"Alloc", "type":"gauge", "value":"test"}`,
			want: want{
				code: http.StatusBadRequest,
			},
		},
	}
	testpath := "/update"
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, testpath, strings.NewReader(test.body))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, request)

			res := w.Result()
			assert.Equal(t, test.want.code, res.StatusCode)
			defer res.Body.Close()

			if test.want.code == http.StatusOK {
				assert.Equal(t, test.want.contentType, res.Header.Get("Content-Type"))
			}
		})
	}
}

func TestValueJSONHandler(t *testing.T) {
	ctx := context.Background()
	configP := config.ServerConfig{}

	memStorage, err := repository.NewMemStorage(ctx, &configP)
	require.NoError(t, err)
	dvalue := int64(1)
	vvalue := 0.1
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "PollCount", MType: models.Counter, Delta: &dvalue})
	memStorage.InsertOrUpdate(ctx, models.Metrics{ID: "Alloc", MType: models.Gauge, Value: &vvalue})
	server := NewServer(memStorage, &configP, nil)
	ts := httptest.NewServer(MetricsRouter(server))
	defer ts.Close()

	type want struct {
		code        int
		contentType string
		body        string
	}
	tests := []struct {
		name   string
		method string
		body   string
		want   want
	}{
		{
			name:   "success",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"counter"}`,
			want: want{
				code:        http.StatusOK,
				contentType: "application/json",
				body:        `{"id":"PollCount","type":"counter","delta":1}`,
			},
		},
		{
			name:   "unknown metric type",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"counter_test"}`,
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "unknown metric name",
			method: http.MethodPost,
			body:   `{"id":"PollCount_test", "type":"counter"}`,
			want: want{
				code: http.StatusNotFound,
			},
		},
		{
			name:   "incorrect metric type",
			method: http.MethodPost,
			body:   `{"id":"PollCount", "type":"gauge"}`,
			want: want{
				code: http.StatusNotFound,
			},
		},
	}
	testpath := "/value"
	for _, test := range tests {
		request, err := http.NewRequest(test.method, ts.URL+testpath, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		require.NoError(t, err)

		resp, err := ts.Client().Do(request)
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, test.want.code, resp.StatusCode)

		if test.want.code == http.StatusOK {
			resBody, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, test.want.contentType, resp.Header.Get("Content-Type"))
			assert.Equal(t, test.want.body, strings.TrimSpace(string(resBody)))
		}
	}
}

func TestPingDB(t *testing.T) {
	type want struct {
		code int
	}
	tests := []struct {
		name       string
		method     string
		mockOption func(m *mocks.MockStorage)
		want       want
	}{
		{
			name:   "success",
			method: http.MethodGet,
			mockOption: func(m *mocks.MockStorage) {
				m.EXPECT().CheckDBConnection().Return(nil).Times(1)
			},
			want: want{
				code: http.StatusOK,
			},
		},
		{
			name:   "no database",
			method: http.MethodGet,
			mockOption: func(m *mocks.MockStorage) {
				m.EXPECT().CheckDBConnection().Return(errors.New("no database")).Times(1)
			},
			want: want{
				code: http.StatusInternalServerError,
			},
		},
		{
			name:   "method not allowed",
			method: http.MethodPost,
			want: want{
				code: http.StatusMethodNotAllowed,
			},
		},
	}
	for _, test := range tests {
		mockctrl := gomock.NewController(t)
		defer mockctrl.Finish()

		mockStorage := mocks.NewMockStorage(mockctrl)

		if test.mockOption != nil {
			test.mockOption(mockStorage)
		}

		configP := config.ServerConfig{
			DatabaseDSN: "dsn",
		}

		server := NewServer(mockStorage, &configP, nil)
		ts := httptest.NewServer(MetricsRouter(server))
		defer ts.Close()

		request, err := http.NewRequest(test.method, ts.URL+"/ping", nil)
		require.NoError(t, err)

		resp, err := ts.Client().Do(request)
		require.NoError(t, err)

		assert.Equal(t, test.want.code, resp.StatusCode)

		defer resp.Body.Close()
	}
}

func TestAuditOnUpdateMetric(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	auditFile := filepath.Join(dir, "audit.txt")

	type received struct {
		method      string
		contentType string
		body        []byte
	}
	gotCh := make(chan received, 1)
	auditServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		gotCh <- received{
			method:      r.Method,
			contentType: r.Header.Get("Content-Type"),
			body:        body,
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer auditServer.Close()

	auditor := audit.NewNotifier()
	auditor.Subscribe(audit.NewFileListener(auditFile))
	auditor.Subscribe(audit.NewHTTPListener(auditServer.URL))

	memStorage, err := repository.NewMemStorage(ctx, &config.ServerConfig{})
	require.NoError(t, err)
	server := NewServer(memStorage, &config.ServerConfig{}, auditor)

	request := httptest.NewRequest(http.MethodPost, "/update/counter/PollCount/1", nil)
	w := httptest.NewRecorder()
	MetricsRouter(server).ServeHTTP(w, request)
	require.Equal(t, http.StatusOK, w.Result().StatusCode)

	// файл-приёмник
	data, err := os.ReadFile(auditFile)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	require.Len(t, lines, 1)

	var fileEvent audit.Event
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &fileEvent))
	assert.Greater(t, fileEvent.Ts, int64(0))
	assert.Equal(t, []string{"PollCount"}, fileEvent.Metrics)
	assert.Equal(t, "192.0.2.1", fileEvent.IPAddress)

	// url-приёмник
	select {
	case got := <-gotCh:
		assert.Equal(t, http.MethodPost, got.method)
		assert.Equal(t, "application/json", got.contentType)

		var urlEvent audit.Event
		require.NoError(t, json.Unmarshal(got.body, &urlEvent))
		assert.Equal(t, []string{"PollCount"}, urlEvent.Metrics)
		assert.Equal(t, "192.0.2.1", urlEvent.IPAddress)
		assert.Equal(t, fileEvent.Ts, urlEvent.Ts)
	case <-time.After(2 * time.Second):
		t.Fatal("audit url receiver got no request")
	}
}

func TestAuditOnBatch(t *testing.T) {
	ctx := context.Background()
	auditFile := filepath.Join(t.TempDir(), "audit.txt")

	auditor := audit.NewNotifier()
	auditor.Subscribe(audit.NewFileListener(auditFile))

	memStorage, err := repository.NewMemStorage(ctx, &config.ServerConfig{})
	require.NoError(t, err)
	server := NewServer(memStorage, &config.ServerConfig{}, auditor)

	body := `[{"id":"Alloc","type":"gauge","value":1.5},{"id":"PollCount","type":"counter","delta":3}]`
	request := httptest.NewRequest(http.MethodPost, "/updates/", strings.NewReader(body))
	w := httptest.NewRecorder()
	MetricsRouter(server).ServeHTTP(w, request)
	require.Equal(t, http.StatusOK, w.Result().StatusCode)

	data, err := os.ReadFile(auditFile)
	require.NoError(t, err)

	var event audit.Event
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(string(data))), &event))
	assert.Greater(t, event.Ts, int64(0))
	assert.ElementsMatch(t, []string{"Alloc", "PollCount"}, event.Metrics)
	assert.Equal(t, "192.0.2.1", event.IPAddress)
}

func TestAuditDisabled(t *testing.T) {
	ctx := context.Background()

	auditFile := filepath.Join(t.TempDir(), "audit.txt")

	memStorage, err := repository.NewMemStorage(ctx, &config.ServerConfig{})
	require.NoError(t, err)
	server := NewServer(memStorage, &config.ServerConfig{}, nil)

	request := httptest.NewRequest(http.MethodPost, "/update/counter/PollCount/1", nil)
	w := httptest.NewRecorder()
	MetricsRouter(server).ServeHTTP(w, request)
	require.Equal(t, http.StatusOK, w.Result().StatusCode)

	_, err = os.Stat(auditFile)
	assert.True(t, os.IsNotExist(err), "audit file must not be created when audit is disabled")
}
