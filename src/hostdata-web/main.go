// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type Config struct {
	Listen          string
	NetdataURL      string
	CoolerURL       string
	CoolerTokenFile string
	StaticDir       string
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadConfig() Config {
	cfg := Config{}
	flag.StringVar(&cfg.Listen, "listen", envOr("HOSTDATA_WEB_LISTEN", "0.0.0.0:18080"), "HTTP listen address")
	flag.StringVar(&cfg.NetdataURL, "netdata", envOr("HOSTDATA_NETDATA_URL", "http://127.0.0.1:29999"), "Netdata agent base URL")
	flag.StringVar(&cfg.CoolerURL, "coolercontrol", envOr("HOSTDATA_COOLERCONTROL_URL", "http://127.0.0.1:11987"), "CoolerControl daemon base URL")
	flag.StringVar(&cfg.CoolerTokenFile, "token-file", envOr("HOSTDATA_CC_TOKEN_FILE", "/etc/hostdata/coolercontrol.token"), "CoolerControl API token file")
	flag.StringVar(&cfg.StaticDir, "static-dir", envOr("HOSTDATA_WEB_STATIC_DIR", ""), "Serve UI from this directory instead of the embedded build")
	flag.Parse()
	cfg.NetdataURL = strings.TrimRight(cfg.NetdataURL, "/")
	cfg.CoolerURL = strings.TrimRight(cfg.CoolerURL, "/")
	return cfg
}

type App struct {
	cfg Config
	nd  *Netdata
	cc  *Cooler
	ui  *UI
	svc *ServiceDiscovery
}

func main() {
	cfg := loadConfig()
	app := &App{
		cfg: cfg,
		nd:  NewNetdata(cfg.NetdataURL),
		cc:  NewCooler(cfg.CoolerURL, cfg.CoolerTokenFile),
		svc: NewServiceDiscovery(),
	}
	ui, err := NewUI(cfg.StaticDir)
	if err != nil {
		log.Fatalf("hostdata-web: UI assets: %v", err)
	}
	app.ui = ui

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", app.handleHealth)
	mux.HandleFunc("GET /api/host/catalog", app.handleCatalog)
	mux.HandleFunc("GET /api/host/data", app.handleHostData)
	mux.HandleFunc("GET /api/host/processes", app.handleProcesses)
	mux.HandleFunc("GET /api/host/services", app.handleServices)
	mux.HandleFunc("POST /api/host/function", app.handleHostFunction)
	mux.HandleFunc("GET /api/fan/overview", app.handleFanOverview)
	mux.HandleFunc("GET /api/fan/profiles", app.handleFanProfiles)
	mux.HandleFunc("PUT /api/fan/control", app.handleFanControl)
	mux.HandleFunc("GET /api/fan/events", app.handleFanEvents)
	mux.Handle("/", app.ui)

	handler := logMiddleware(gzipMiddleware(mux, cfg))
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("hostdata-web listening on %s (netdata=%s coolercontrol=%s)", cfg.Listen, cfg.NetdataURL, cfg.CoolerURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("hostdata-web: listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func shouldLogRequest(path string) bool {
	switch path {
	case "/api/health", "/api/host/catalog", "/api/host/data", "/api/host/processes", "/api/host/services",
		"/api/fan/overview", "/api/fan/events":
		return false
	}
	return strings.HasPrefix(path, "/api/")
}

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		// Keep the journal clean: polling reads are not logged, and mutations log path only.
		if shouldLogRequest(r.URL.Path) && r.Method != http.MethodGet {
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// gzipMiddleware compresses JSON/text/static responses. SSE is left untouched.
func gzipMiddleware(next http.Handler, cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/fan/events" || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer func() {
			if gw.gz != nil {
				_ = gw.gz.Close()
			}
		}()
		next.ServeHTTP(gw, r)
	})
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	compress    bool
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	ct := w.Header().Get("Content-Type")
	compressible := strings.Contains(ct, "application/json") ||
		strings.Contains(ct, "text/") ||
		strings.Contains(ct, "javascript") ||
		strings.Contains(ct, "image/svg")
	if code == http.StatusOK && compressible && w.Header().Get("Content-Encoding") == "" {
		w.compress = true
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length")
		w.Header().Add("Vary", "Accept-Encoding")
		w.gz = gzip.NewWriter(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.compress && w.gz != nil {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *gzipResponseWriter) Flush() {
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// readBody reads a bounded request body.
func readBody(r *http.Request, max int64) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, max))
}
