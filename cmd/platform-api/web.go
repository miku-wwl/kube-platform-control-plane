package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"time"
)

const runtimeAddress = "127.0.0.1:8090"

func loopback(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

func localRequest(r *http.Request) bool {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if !loopback(host) {
		return false
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || (len(origins) == 1 && origins[0] == "http://"+r.Host)
}

func productionHandler(api http.Handler, site fs.FS, ready func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		if !localRequest(r) {
			deliveryError(w, http.StatusForbidden, "ConsoleAccessDenied", "Use the local Console origin.")
			return
		}

		switch {
		case r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/"):
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				site := r.Header.Get("Sec-Fetch-Site")
				if site != "" && site != "same-origin" && site != "none" {
					deliveryError(w, http.StatusForbidden, "ConsoleAccessDenied", "Use the local Console origin.")
					return
				}
				kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil || kind != "application/json" {
					deliveryError(w, http.StatusUnsupportedMediaType, "JSONRequired", "Send application/json to change a resource.")
					return
				}
			}
			api.ServeHTTP(w, r)
		case r.URL.Path == "/livez" || r.URL.Path == "/readyz":
			if !readMethod(w, r) {
				return
			}
			if r.URL.Path == "/readyz" && ready != nil {
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
				defer cancel()
				if err := ready(ctx); err != nil {
					deliveryError(w, http.StatusServiceUnavailable, "KubernetesUnavailable", "The management Kubernetes API is unavailable.")
					return
				}
			}
			w.WriteHeader(http.StatusOK)
		default:
			serveConsole(w, r, site)
		}
	})
}

func readMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	return false
}

func serveConsole(w http.ResponseWriter, r *http.Request, site fs.FS) {
	if !readMethod(w, r) {
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	// Resolve only paths relative to the packaged site. The SPA fallback is
	// for navigation routes, including a trailing slash.
	name = strings.TrimSuffix(name, "/")
	if name == "" {
		name = "index.html"
	}
	if site == nil || !fs.ValidPath(name) || strings.Contains(name, "\\") {
		http.NotFound(w, r)
		return
	}
	payload, err := fs.ReadFile(site, name)
	if errors.Is(err, fs.ErrNotExist) && path.Ext(path.Base(name)) == "" && name != "assets" && !strings.HasPrefix(name, "assets/") && name != "licenses" && !strings.HasPrefix(name, "licenses/") {
		name = "index.html"
		payload, err = fs.ReadFile(site, name)
	}
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	// Minimal images may not ship the host MIME database.
	switch path.Ext(name) {
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	case ".LICENSE":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(payload))
}

func deliveryError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}
