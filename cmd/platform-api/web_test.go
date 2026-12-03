package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestProductionDelivery(t *testing.T) {
	files := fstest.MapFS{
		"index.html":                {Data: []byte("<!doctype html><div>console</div>")},
		"assets/main-hashed.js":     {Data: []byte("export {}")},
		"assets/inter-hashed.woff2": {Data: []byte("font fixture")},
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handler := productionHandler(api, files, nil)
	for _, tc := range []struct {
		url, media, cache, body string
		status                  int
	}{
		{"/", "text/html", "no-store", ">console<", 200},
		{"/environments/apps/e/plan/plan-1", "text/html", "no-store", ">console<", 200},
		{"/assets/main-hashed.js", "text/javascript", "immutable", "export", 200},
		{"/assets/inter-hashed.woff2", "font/woff2", "immutable", "font fixture", 200},
		{"/assets/missing.js", "text/plain", "no-store", "404", 404},
		{"/assets/%2e%2e/index.html", "text/plain", "no-store", "404", 404},
		{"/api/health", "", "no-store", "", 204},
		{"/api/missing", "text/plain", "no-store", "404", 404},
	} {
		t.Run(tc.url, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090"+tc.url, nil))
			if w.Code != tc.status || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.media) ||
				!strings.Contains(w.Header().Get("Cache-Control"), tc.cache) || !strings.Contains(w.Body.String(), tc.body) {
				t.Fatalf("unexpected response %d %v %q", w.Code, w.Header(), w.Body)
			}
		})
	}
}

func TestLoopbackMutationBoundary(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	handler := productionHandler(api, nil, nil)
	for _, tc := range []struct {
		host, origin, fetchSite, media string
		status                         int
	}{
		{"127.0.0.1:8090", "http://127.0.0.1:8090", "same-origin", "application/json", 201},
		{"localhost:4567", "", "", "application/json; charset=utf-8", 201},
		{"[::1]:8090", "", "", "application/json", 201},
		{"console.example.invalid", "", "", "application/json", 403},
		{"127.0.0.1:8090", "http://127.0.0.1:8888", "same-site", "application/json", 403},
		{"127.0.0.1:8090", "null", "cross-site", "application/json", 403},
		{"127.0.0.1:8090", "", "cross-site", "application/json", 403},
		{"127.0.0.1:8090", "", "", "text/plain", 415},
	} {
		r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/environments", strings.NewReader("{}"))
		for key, value := range map[string]string{"Origin": tc.origin, "Sec-Fetch-Site": tc.fetchSite, "Content-Type": tc.media} {
			if value != "" {
				r.Header.Set(key, value)
			}
		}
		r.Header.Set("X-Forwarded-Host", "localhost:8090")
		r.Header.Set("X-Forwarded-User", "operator")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%+v received %d", tc, w.Code)
		}
	}
}

func TestProbeDistinguishesProcessFromKubernetes(t *testing.T) {
	handler := productionHandler(http.NotFoundHandler(), nil, func(context.Context) error {
		return errors.New("private transport diagnostic")
	})
	for path, status := range map[string]int{"/livez": http.StatusOK, "/readyz": http.StatusServiceUnavailable} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil))
		if w.Code != status || strings.Contains(w.Body.String(), "private transport") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}
