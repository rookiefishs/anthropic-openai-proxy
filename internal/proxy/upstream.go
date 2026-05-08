package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

func (a *App) callAnthropic(ctx context.Context, body AnthropicRequest) (AnthropicResponse, int, error) {
	cfg := a.getConfig()
	reqID, _ := ctx.Value(requestIDKey{}).(string)
	payload, err := json.Marshal(body)
	if err != nil {
		logError("upstream_marshal_failed id=%s error=%q", reqID, err.Error())
		return AnthropicResponse{}, http.StatusInternalServerError, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.UpstreamMessagesURL, bytes.NewReader(payload))
	if err != nil {
		logWarn("upstream_request_build_failed id=%s url=%s error=%q", reqID, cfg.UpstreamMessagesURL, err.Error())
		return AnthropicResponse{}, http.StatusBadRequest, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if cfg.UpstreamKey != "" {
		setUpstreamAuthHeaders(req.Header, cfg.UpstreamKey)
	}

	a.mu.RLock()
	client := a.client
	a.mu.RUnlock()

	start := time.Now()
	logInfo("upstream_request_start id=%s url=%s model=%s stream=%t messages=%d tools=%d payload_bytes=%d",
		reqID, cfg.UpstreamMessagesURL, body.Model, body.Stream, len(body.Messages), len(body.Tools), len(payload))
	resp, err := client.Do(req)
	if err != nil {
		logWarn("upstream_request_failed id=%s url=%s duration_ms=%d error=%q",
			reqID, cfg.UpstreamMessagesURL, time.Since(start).Milliseconds(), err.Error())
		return AnthropicResponse{}, http.StatusBadGateway, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		logWarn("upstream_response_error id=%s url=%s status=%d duration_ms=%d body=%q",
			reqID, cfg.UpstreamMessagesURL, resp.StatusCode, time.Since(start).Milliseconds(), truncateForLog(string(respBody), 2000))
		return AnthropicResponse{}, resp.StatusCode, fmt.Errorf("upstream %d: %s", resp.StatusCode, string(respBody))
	}

	var out AnthropicResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		logWarn("upstream_parse_failed id=%s status=%d duration_ms=%d body=%q error=%q",
			reqID, resp.StatusCode, time.Since(start).Milliseconds(), truncateForLog(string(respBody), 2000), err.Error())
		return AnthropicResponse{}, http.StatusBadGateway, fmt.Errorf("parse upstream response: %w; body=%s", err, string(respBody))
	}
	logInfo("upstream_response_success id=%s status=%d duration_ms=%d response_id=%s stop_reason=%s input_tokens=%d output_tokens=%d",
		reqID, resp.StatusCode, time.Since(start).Milliseconds(), out.ID, out.StopReason, out.Usage.InputTokens, out.Usage.OutputTokens)
	return out, http.StatusOK, nil
}

func truncateForLog(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}
