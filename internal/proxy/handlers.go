package proxy

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type ErrorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type,omitempty"`
		Code    string `json:"code,omitempty"`
	} `json:"error"`
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		notFound(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, a.indexHTML)
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, a.safeConfig())
	case http.MethodPost:
		var req struct {
			ListenAddr          string `json:"listen_addr"`
			UpstreamMessagesURL string `json:"upstream_messages_url"`
			UpstreamKey         string `json:"upstream_key"`
			LocalAPIKey         string `json:"local_api_key"`
			AllowAnyLocalKey    bool   `json:"allow_any_local_key"`
			DefaultModel        string `json:"default_model"`
			DefaultMaxTokens    int    `json:"default_max_tokens"`
			RequestTimeoutSec   int    `json:"request_timeout_sec"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}

		current := a.getConfig()
		next := current
		next.ListenAddr = req.ListenAddr
		next.UpstreamMessagesURL = req.UpstreamMessagesURL
		next.DefaultModel = req.DefaultModel
		next.DefaultMaxTokens = req.DefaultMaxTokens
		next.RequestTimeoutSec = req.RequestTimeoutSec
		next.AllowAnyLocalKey = req.AllowAnyLocalKey
		if strings.TrimSpace(req.UpstreamKey) != "" {
			next.UpstreamKey = strings.TrimSpace(req.UpstreamKey)
		}
		if strings.TrimSpace(req.LocalAPIKey) != "" {
			next.LocalAPIKey = strings.TrimSpace(req.LocalAPIKey)
		}

		if err := a.updateConfig(next); err != nil {
			logWarn("config_update_failed id=%s error=%q", requestIDFromContext(r), err.Error())
			writeError(w, http.StatusBadRequest, "config_error", err.Error())
			return
		}
		safe := a.safeConfig()
		logInfo("config_updated id=%s listen=%s upstream=%s model=%s max_tokens=%d timeout_sec=%d has_local_key=%t has_upstream_key=%t",
			requestIDFromContext(r),
			safe.ListenAddr,
			safe.UpstreamMessagesURL,
			safe.DefaultModel,
			safe.DefaultMaxTokens,
			safe.RequestTimeoutSec,
			safe.HasLocalAPIKey,
			safe.HasUpstreamKey,
		)
		writeJSON(w, http.StatusOK, a.safeConfig())
	default:
		methodNotAllowed(w)
	}
}

func (a *App) handleTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	cfg := a.getConfig()
	prompt := "hi"
	var req struct {
		Prompt string `json:"prompt"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if strings.TrimSpace(req.Prompt) != "" {
		prompt = req.Prompt
	}

	openAIReq := OpenAIRequest{
		Model: cfg.DefaultModel,
		Messages: []map[string]interface{}{{
			"role":    "user",
			"content": prompt,
		}},
	}
	resp, status, err := a.performChat(r.Context(), openAIReq)
	if err != nil {
		writeError(w, status, "test_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := a.safeConfig()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "ok",
		"upstream": cfg.UpstreamMessagesURL,
		"model":    cfg.DefaultModel,
	})
}

func (a *App) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "auth_error", "missing or invalid bearer token")
		return
	}

	cfg := a.getConfig()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"object": "list",
		"data": []map[string]interface{}{{
			"id":       cfg.DefaultModel,
			"object":   "model",
			"created":  1700000000,
			"owned_by": "proxy",
		}},
	})
}

func (a *App) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "auth_error", "missing or invalid bearer token")
		return
	}

	var req OpenAIRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		logWarn("chat_invalid_json id=%s error=%q", requestIDFromContext(r), err.Error())
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	logInfo("chat_request id=%s model=%s stream=%t messages=%d tools=%d",
		requestIDFromContext(r), req.Model, req.Stream, len(req.Messages), len(req.Tools))
	if req.Stream {
		a.handleChatCompletionsStream(w, r, req)
		return
	}

	resp, status, err := a.performChat(r.Context(), req)
	if err != nil {
		logWarn("chat_failed id=%s status=%d error=%q", requestIDFromContext(r), status, err.Error())
		writeError(w, status, "upstream_error", err.Error())
		return
	}
	logInfo("chat_success id=%s response_id=%s model=%s choices=%d prompt_tokens=%d completion_tokens=%d",
		requestIDFromContext(r), resp.ID, resp.Model, len(resp.Choices), resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleResponses(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	if !a.authorized(r) {
		writeError(w, http.StatusUnauthorized, "auth_error", "missing or invalid bearer token")
		return
	}

	var req ResponsesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		logWarn("responses_invalid_json id=%s error=%q", requestIDFromContext(r), err.Error())
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	logInfo("responses_request id=%s model=%s stream=%t tools=%d input_type=%T",
		requestIDFromContext(r), req.Model, req.Stream, len(req.Tools), req.Input)
	if req.Stream {
		a.handleResponsesStream(w, r, req)
		return
	}

	resp, status, err := a.performResponse(r.Context(), req)
	if err != nil {
		logWarn("responses_failed id=%s status=%d error=%q", requestIDFromContext(r), status, err.Error())
		writeError(w, status, "upstream_error", err.Error())
		return
	}
	logInfo("responses_success id=%s response_id=%s model=%s output_items=%d input_tokens=%d output_tokens=%d",
		requestIDFromContext(r), resp.ID, resp.Model, len(resp.Output), resp.Usage.InputTokens, resp.Usage.OutputTokens)
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) authorized(r *http.Request) bool {
	cfg := a.getConfig()
	if cfg.LocalAPIKey == "" {
		return true
	}

	expectedToken := normalizeBearerToken(cfg.LocalAPIKey)
	expected := []byte(expectedToken)
	auth := r.Header.Get("Authorization")
	bearerToken := ""
	if strings.TrimSpace(auth) != "" {
		bearerToken = normalizeBearerToken(auth)
		if allowAnyLocalKey(cfg) && bearerToken != "" {
			logInfo("auth_success id=%s method=bearer mode=allow_any_local_key token=%s token_len=%d",
				requestIDFromContext(r), maskSecret(bearerToken), secretLength(bearerToken))
			return true
		}
		if subtle.ConstantTimeCompare([]byte(bearerToken), expected) == 1 {
			logInfo("auth_success id=%s method=bearer", requestIDFromContext(r))
			return true
		}
	}

	xAPIKeyToken := ""
	for _, header := range []string{"x-api-key", "X-API-Key"} {
		token := normalizeBearerToken(strings.TrimSpace(r.Header.Get(header)))
		if token != "" {
			xAPIKeyToken = token
		}
		if allowAnyLocalKey(cfg) && token != "" {
			logInfo("auth_success id=%s method=x-api-key mode=allow_any_local_key token=%s token_len=%d",
				requestIDFromContext(r), maskSecret(token), secretLength(token))
			return true
		}
		if token != "" && subtle.ConstantTimeCompare([]byte(token), expected) == 1 {
			logInfo("auth_success id=%s method=x-api-key", requestIDFromContext(r))
			return true
		}
	}

	logWarn("auth_failed id=%s auth=%s has_x_api_key=%t expected=%s expected_len=%d bearer_token=%s bearer_len=%d x_api_key_token=%s x_api_key_len=%d",
		requestIDFromContext(r),
		authHeaderKind(auth),
		strings.TrimSpace(r.Header.Get("x-api-key")) != "",
		maskSecret(expectedToken),
		secretLength(expectedToken),
		maskSecret(bearerToken),
		secretLength(bearerToken),
		maskSecret(xAPIKeyToken),
		secretLength(xAPIKeyToken),
	)
	return false
}

func allowAnyLocalKey(cfg Config) bool {
	if !cfg.AllowAnyLocalKey {
		return false
	}
	return strings.HasPrefix(cfg.ListenAddr, "127.0.0.1:") || strings.HasPrefix(cfg.ListenAddr, "localhost:")
}

func normalizeBearerToken(token string) string {
	token = strings.TrimSpace(token)
	for {
		fields := strings.Fields(token)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "Bearer") {
			return token
		}
		token = strings.TrimSpace(token[len(fields[0]):])
	}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, typ string, message string) {
	var resp ErrorResponse
	resp.Error.Message = message
	resp.Error.Type = typ
	resp.Error.Code = strconv.Itoa(status)
	writeJSON(w, status, resp)
}

func methodNotAllowed(w http.ResponseWriter) {
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
}

func notFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "not found")
}
