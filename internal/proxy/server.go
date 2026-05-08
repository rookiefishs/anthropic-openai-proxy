package proxy

import (
	"bufio"
	"context"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

type requestIDKey struct{}

func Run(cfg Config, configPath, workDir, indexHTML string) error {
	logFile, err := setupLogger(workDir)
	if err != nil {
		return err
	}
	defer logFile.Close()

	app := NewApp(configPath, cfg, indexHTML)

	mux := http.NewServeMux()
	mux.HandleFunc("/", app.handleIndex)
	mux.HandleFunc("/api/config", app.handleConfig)
	mux.HandleFunc("/api/test", app.handleTest)
	mux.HandleFunc("/health", app.handleHealth)
	mux.HandleFunc("/v1/models", app.handleModels)
	mux.HandleFunc("/v1/responses", app.handleResponses)
	mux.HandleFunc("/v1/chat/completions", app.handleChatCompletions)

	logInfo("proxy_start listen=%s base_url=http://%s/v1 config=%s model=%s upstream=%s local_key=%s upstream_key=%s",
		cfg.ListenAddr,
		cfg.ListenAddr,
		configPath,
		cfg.DefaultModel,
		cfg.UpstreamMessagesURL,
		maskSecret(cfg.LocalAPIKey),
		maskSecret(cfg.UpstreamKey),
	)
	logInfo("config_page url=http://%s/", cfg.ListenAddr)

	if err := http.ListenAndServe(cfg.ListenAddr, loggingMiddleware(mux)); err != nil {
		logError("server_exit error=%q", err.Error())
		return err
	}
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return h.Hijack()
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := strings.TrimSpace(r.Header.Get(requestIDHeader))
		if reqID == "" {
			reqID = newRequestID()
		}
		w.Header().Set(requestIDHeader, reqID)
		ctx := context.WithValue(r.Context(), requestIDKey{}, reqID)
		r = r.WithContext(ctx)
		rec := &statusRecorder{ResponseWriter: w}

		logInfo("request_start id=%s method=%s path=%s query=%q remote=%s ua=%q auth=%s x_api_key=%t",
			reqID,
			r.Method,
			r.URL.Path,
			r.URL.RawQuery,
			remoteIP(r.RemoteAddr),
			r.UserAgent(),
			authHeaderKind(r.Header.Get("Authorization")),
			strings.TrimSpace(r.Header.Get("x-api-key")) != "",
		)
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		elapsed := time.Since(start)
		level := "INFO"
		if rec.status >= 500 {
			level = "ERROR"
		} else if rec.status >= 400 {
			level = "WARN"
		}
		log.Printf("level=%s request_end id=%s method=%s path=%s status=%d bytes=%d duration_ms=%d",
			level,
			reqID,
			r.Method,
			r.URL.Path,
			rec.status,
			rec.bytes,
			elapsed.Milliseconds(),
		)
	})
}

func authHeaderKind(auth string) string {
	auth = strings.TrimSpace(auth)
	if auth == "" {
		return "none"
	}
	if strings.HasPrefix(auth, "Bearer ") {
		return "bearer"
	}
	return "other"
}
