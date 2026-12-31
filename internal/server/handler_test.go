package server

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/experiment"
)

func TestHTTP(t *testing.T) {
	m, err := experiment.New(config.Config{Root: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(m, slog.Default())
	const start = "/api/experiments/start"
	for _, tc := range []struct {
		method, path, body string
		code               int
	}{
		{"GET", "/", "", 200}, {"GET", "/app.js", "", 200}, {"GET", "/style.css", "", 200},
		{"GET", "/config.json", "", 404}, {"GET", "/api/status", "", 200},
		{"GET", start, "", 405}, {"POST", start, "null", 400}, {"POST", start, "{}{}", 400},
		{"POST", start, `{"exe":"x"}`, 400}, {"POST", start, `{"memo":"` + strings.Repeat("a", 17000) + `"}`, 413},
		{"POST", "/api/experiments/stop", "{}", 409}, {"POST", start, "", 415},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || w.Body.Len() == 0 {
			t.Errorf("%s %s: %d", tc.method, tc.path, w.Code)
		}
	}
	req := httptest.NewRequest("POST", start, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Errorf("cross-site: %d", w.Code)
	}
}
