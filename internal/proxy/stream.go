package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type anthropicStreamEvent struct {
	Type    string `json:"type"`
	Message struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
	Index        int `json:"index"`
	ContentBlock struct {
		Type  string                 `json:"type"`
		ID    string                 `json:"id"`
		Name  string                 `json:"name"`
		Input map[string]interface{} `json:"input"`
	} `json:"content_block"`
	Delta struct {
		Type         string      `json:"type"`
		Text         string      `json:"text"`
		PartialJSON  string      `json:"partial_json"`
		StopReason   string      `json:"stop_reason"`
		StopSequence interface{} `json:"stop_sequence"`
	} `json:"delta"`
	Usage struct {
		InputTokens          int `json:"input_tokens"`
		OutputTokens         int `json:"output_tokens"`
		CacheReadInputTokens int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type openAIStreamChunk struct {
	ID      string                 `json:"id"`
	Object  string                 `json:"object"`
	Created int64                  `json:"created"`
	Model   string                 `json:"model"`
	Choices []openAIStreamChoice   `json:"choices"`
	Usage   map[string]interface{} `json:"usage,omitempty"`
}

type openAIStreamChoice struct {
	Index        int                    `json:"index"`
	Delta        map[string]interface{} `json:"delta"`
	FinishReason interface{}            `json:"finish_reason"`
}

func (a *App) handleChatCompletionsStream(w http.ResponseWriter, r *http.Request, req OpenAIRequest) {
	reqID := requestIDFromContext(r)
	anthropicReq, model, status, err := a.buildAnthropicRequest(req, true)
	if err != nil {
		logWarn("chat_stream_build_failed id=%s status=%d error=%q", reqID, status, err.Error())
		writeError(w, status, "stream_error", err.Error())
		return
	}

	upstream, status, err := a.callAnthropicStream(r.Context(), anthropicReq)
	if err != nil {
		logWarn("chat_stream_upstream_failed id=%s status=%d error=%q", reqID, status, err.Error())
		writeError(w, status, "upstream_error", err.Error())
		return
	}
	defer upstream.Body.Close()

	flusher, ok := w.(http.Flusher)
	if !ok {
		logError("chat_stream_unsupported id=%s", reqID)
		writeError(w, http.StatusInternalServerError, "stream_error", "http streaming is not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	streamID := "chatcmpl-" + fmt.Sprintf("%x", time.Now().UnixNano())
	created := time.Now().Unix()
	sentRole := false
	finishReason := "stop"
	toolIndexByBlock := map[int]int{}
	chunkCount := 0
	textBytes := 0
	toolDeltaCount := 0

	scanner := bufio.NewScanner(upstream.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var dataLines []string

	flushEvent := func() bool {
		if len(dataLines) == 0 {
			return true
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		if raw == "[DONE]" {
			return false
		}

		var ev anthropicStreamEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			return true
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.ID != "" {
				streamID = ev.Message.ID
			}
			if ev.Message.Model != "" && model == "" {
				model = ev.Message.Model
			}
			if !sentRole {
				writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{"role": "assistant"}, nil, nil)
				flusher.Flush()
				sentRole = true
			}
		case "content_block_start":
			if ev.ContentBlock.Type == "tool_use" {
				if !sentRole {
					writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{"role": "assistant"}, nil, nil)
					sentRole = true
				}
				toolIndex := len(toolIndexByBlock)
				toolIndexByBlock[ev.Index] = toolIndex
				writeOpenAIStreamToolCallStart(w, streamID, created, model, toolIndex, ev.ContentBlock.ID, ev.ContentBlock.Name)
				flusher.Flush()
			}
		case "content_block_delta":
			if ev.Delta.Text != "" {
				if !sentRole {
					writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{"role": "assistant"}, nil, nil)
					sentRole = true
				}
				writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{"content": ev.Delta.Text}, nil, nil)
				chunkCount++
				textBytes += len(ev.Delta.Text)
				flusher.Flush()
			} else if ev.Delta.PartialJSON != "" {
				if !sentRole {
					writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{"role": "assistant"}, nil, nil)
					sentRole = true
				}
				toolIndex, ok := toolIndexByBlock[ev.Index]
				if !ok {
					toolIndex = len(toolIndexByBlock)
					toolIndexByBlock[ev.Index] = toolIndex
				}
				writeOpenAIStreamToolCallArgs(w, streamID, created, model, toolIndex, ev.Delta.PartialJSON)
				chunkCount++
				toolDeltaCount++
				flusher.Flush()
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				finishReason = mapFinishReason(ev.Delta.StopReason)
			}
		case "message_stop":
			writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{}, finishReason, nil)
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			flusher.Flush()
			logInfo("chat_stream_done id=%s stream_id=%s finish=%s chunks=%d text_bytes=%d tool_deltas=%d",
				reqID, streamID, finishReason, chunkCount, textBytes, toolDeltaCount)
			return false
		}
		return true
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if !flushEvent() {
				return
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if len(dataLines) > 0 {
		_ = flushEvent()
	}
	if err := scanner.Err(); err != nil {
		logWarn("chat_stream_scan_error id=%s error=%q", reqID, err.Error())
	}
	writeOpenAIStreamChunk(w, streamID, created, model, map[string]interface{}{}, finishReason, nil)
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	flusher.Flush()
	logInfo("chat_stream_closed id=%s stream_id=%s finish=%s chunks=%d text_bytes=%d tool_deltas=%d",
		reqID, streamID, finishReason, chunkCount, textBytes, toolDeltaCount)
}

func (a *App) handleResponsesStream(w http.ResponseWriter, r *http.Request, req ResponsesRequest) {
	reqID := requestIDFromContext(r)
	openAIReq, err := responsesToOpenAIRequest(req)
	if err != nil {
		logWarn("responses_stream_input_failed id=%s error=%q", reqID, err.Error())
		writeError(w, http.StatusBadRequest, "stream_error", err.Error())
		return
	}
	anthropicReq, model, status, err := a.buildAnthropicRequest(openAIReq, true)
	if err != nil {
		logWarn("responses_stream_build_failed id=%s status=%d error=%q", reqID, status, err.Error())
		writeError(w, status, "stream_error", err.Error())
		return
	}

	upstream, status, err := a.callAnthropicStream(r.Context(), anthropicReq)
	if err != nil {
		logWarn("responses_stream_upstream_failed id=%s status=%d error=%q", reqID, status, err.Error())
		writeError(w, status, "upstream_error", err.Error())
		return
	}
	defer upstream.Body.Close()

	flusher, ok := w.(http.Flusher)
	if !ok {
		logError("responses_stream_unsupported id=%s", reqID)
		writeError(w, http.StatusInternalServerError, "stream_error", "http streaming is not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	responseID := "resp_" + fmt.Sprintf("%x", time.Now().UnixNano())
	outputIndex := 0
	contentIndex := 0
	messageStarted := false
	finishReason := "stop"
	toolIndexByBlock := map[int]int{}
	toolIDByBlock := map[int]string{}
	toolArgsByBlock := map[int]string{}
	toolItemByBlock := map[int]map[string]interface{}{}
	chunkCount := 0
	textBytes := 0
	toolDeltaCount := 0

	scanner := bufio.NewScanner(upstream.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var dataLines []string

	flushEvent := func() bool {
		if len(dataLines) == 0 {
			return true
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		if raw == "[DONE]" {
			return false
		}

		var ev anthropicStreamEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			return true
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.ID != "" {
				responseID = strings.Replace(ev.Message.ID, "msg_", "resp_", 1)
			}
			if ev.Message.Model != "" && model == "" {
				model = ev.Message.Model
			}
			writeResponsesStreamEvent(w, "response.created", map[string]interface{}{
				"type": "response.created",
				"response": map[string]interface{}{
					"id":         responseID,
					"object":     "response",
					"created_at": time.Now().Unix(),
					"status":     "in_progress",
					"model":      model,
					"output":     []interface{}{},
				},
			})
			flusher.Flush()
		case "content_block_start":
			if ev.ContentBlock.Type == "tool_use" {
				toolIndex := len(toolIndexByBlock)
				toolIndexByBlock[ev.Index] = toolIndex
				toolIDByBlock[ev.Index] = ev.ContentBlock.ID
				toolItem := map[string]interface{}{
					"id":        ev.ContentBlock.ID,
					"type":      "function_call",
					"status":    "in_progress",
					"call_id":   ev.ContentBlock.ID,
					"name":      ev.ContentBlock.Name,
					"arguments": "",
				}
				toolItemByBlock[ev.Index] = toolItem
				writeResponsesStreamEvent(w, "response.output_item.added", map[string]interface{}{
					"type":         "response.output_item.added",
					"output_index": toolIndex,
					"item":         toolItem,
				})
				flusher.Flush()
			} else if !messageStarted {
				messageStarted = true
				writeResponsesStreamEvent(w, "response.output_item.added", map[string]interface{}{
					"type":         "response.output_item.added",
					"output_index": outputIndex,
					"item": map[string]interface{}{
						"id":      "msg_" + fmt.Sprintf("%x", time.Now().UnixNano()),
						"type":    "message",
						"status":  "in_progress",
						"role":    "assistant",
						"content": []interface{}{},
					},
				})
				writeResponsesStreamEvent(w, "response.content_part.added", map[string]interface{}{
					"type":          "response.content_part.added",
					"item_id":       responseID,
					"output_index":  outputIndex,
					"content_index": contentIndex,
					"part": map[string]interface{}{
						"type":        "output_text",
						"text":        "",
						"annotations": []interface{}{},
					},
				})
				flusher.Flush()
			}
		case "content_block_delta":
			if ev.Delta.Text != "" {
				if !messageStarted {
					messageStarted = true
					writeResponsesStreamEvent(w, "response.output_item.added", map[string]interface{}{
						"type":         "response.output_item.added",
						"output_index": outputIndex,
						"item": map[string]interface{}{
							"id":      "msg_" + fmt.Sprintf("%x", time.Now().UnixNano()),
							"type":    "message",
							"status":  "in_progress",
							"role":    "assistant",
							"content": []interface{}{},
						},
					})
				}
				writeResponsesStreamEvent(w, "response.output_text.delta", map[string]interface{}{
					"type":          "response.output_text.delta",
					"item_id":       responseID,
					"output_index":  outputIndex,
					"content_index": contentIndex,
					"delta":         ev.Delta.Text,
				})
				chunkCount++
				textBytes += len(ev.Delta.Text)
				flusher.Flush()
			} else if ev.Delta.PartialJSON != "" {
				toolIndex, ok := toolIndexByBlock[ev.Index]
				if !ok {
					toolIndex = len(toolIndexByBlock)
					toolIndexByBlock[ev.Index] = toolIndex
				}
				toolArgsByBlock[ev.Index] += ev.Delta.PartialJSON
				writeResponsesStreamEvent(w, "response.function_call_arguments.delta", map[string]interface{}{
					"type":         "response.function_call_arguments.delta",
					"item_id":      toolIDByBlock[ev.Index],
					"output_index": toolIndex,
					"delta":        ev.Delta.PartialJSON,
				})
				chunkCount++
				toolDeltaCount++
				flusher.Flush()
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				finishReason = mapFinishReason(ev.Delta.StopReason)
			}
		case "message_stop":
			for blockIndex, toolIndex := range toolIndexByBlock {
				item := toolItemByBlock[blockIndex]
				if item == nil {
					item = map[string]interface{}{
						"id":      toolIDByBlock[blockIndex],
						"type":    "function_call",
						"call_id": toolIDByBlock[blockIndex],
					}
				}
				item["status"] = "completed"
				item["arguments"] = toolArgsByBlock[blockIndex]
				writeResponsesStreamEvent(w, "response.function_call_arguments.done", map[string]interface{}{
					"type":         "response.function_call_arguments.done",
					"item_id":      toolIDByBlock[blockIndex],
					"output_index": toolIndex,
					"arguments":    toolArgsByBlock[blockIndex],
				})
				writeResponsesStreamEvent(w, "response.output_item.done", map[string]interface{}{
					"type":         "response.output_item.done",
					"output_index": toolIndex,
					"item":         item,
				})
			}
			if messageStarted {
				writeResponsesStreamEvent(w, "response.output_text.done", map[string]interface{}{
					"type":          "response.output_text.done",
					"item_id":       responseID,
					"output_index":  outputIndex,
					"content_index": contentIndex,
					"text":          "",
				})
			}
			writeResponsesStreamEvent(w, "response.completed", map[string]interface{}{
				"type": "response.completed",
				"response": map[string]interface{}{
					"id":     responseID,
					"object": "response",
					"status": "completed",
					"model":  model,
					"usage": map[string]interface{}{
						"input_tokens":  ev.Usage.InputTokens,
						"output_tokens": ev.Usage.OutputTokens,
						"total_tokens":  ev.Usage.InputTokens + ev.Usage.OutputTokens,
					},
					"finish_reason": finishReason,
				},
			})
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			flusher.Flush()
			logInfo("responses_stream_done id=%s response_id=%s finish=%s chunks=%d text_bytes=%d tool_deltas=%d",
				reqID, responseID, finishReason, chunkCount, textBytes, toolDeltaCount)
			return false
		}
		return true
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if !flushEvent() {
				return
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if len(dataLines) > 0 {
		_ = flushEvent()
	}
	if err := scanner.Err(); err != nil {
		logWarn("responses_stream_scan_error id=%s error=%q", reqID, err.Error())
	}
	writeResponsesStreamEvent(w, "response.completed", map[string]interface{}{
		"type": "response.completed",
		"response": map[string]interface{}{
			"id":     responseID,
			"object": "response",
			"status": "completed",
			"model":  model,
		},
	})
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	flusher.Flush()
	logInfo("responses_stream_closed id=%s response_id=%s finish=%s chunks=%d text_bytes=%d tool_deltas=%d",
		reqID, responseID, finishReason, chunkCount, textBytes, toolDeltaCount)
}

func (a *App) callAnthropicStream(ctx context.Context, body AnthropicRequest) (*http.Response, int, error) {
	cfg := a.getConfig()
	reqID, _ := ctx.Value(requestIDKey{}).(string)
	payload, err := json.Marshal(body)
	if err != nil {
		logError("upstream_stream_marshal_failed id=%s error=%q", reqID, err.Error())
		return nil, http.StatusInternalServerError, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.UpstreamMessagesURL, bytes.NewReader(payload))
	if err != nil {
		logWarn("upstream_stream_request_build_failed id=%s url=%s error=%q", reqID, cfg.UpstreamMessagesURL, err.Error())
		return nil, http.StatusBadRequest, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	if cfg.UpstreamKey != "" {
		setUpstreamAuthHeaders(httpReq.Header, cfg.UpstreamKey)
	}

	a.mu.RLock()
	client := a.client
	a.mu.RUnlock()

	start := time.Now()
	logInfo("upstream_stream_start id=%s url=%s model=%s messages=%d tools=%d payload_bytes=%d",
		reqID, cfg.UpstreamMessagesURL, body.Model, len(body.Messages), len(body.Tools), len(payload))
	resp, err := client.Do(httpReq)
	if err != nil {
		logWarn("upstream_stream_failed id=%s url=%s duration_ms=%d error=%q",
			reqID, cfg.UpstreamMessagesURL, time.Since(start).Milliseconds(), err.Error())
		return nil, http.StatusBadGateway, err
	}
	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		logWarn("upstream_stream_response_error id=%s url=%s status=%d duration_ms=%d body=%q",
			reqID, cfg.UpstreamMessagesURL, resp.StatusCode, time.Since(start).Milliseconds(), truncateForLog(string(respBody), 2000))
		return nil, resp.StatusCode, fmt.Errorf("upstream %d: %s", resp.StatusCode, string(respBody))
	}
	logInfo("upstream_stream_connected id=%s status=%d duration_ms=%d", reqID, resp.StatusCode, time.Since(start).Milliseconds())
	return resp, http.StatusOK, nil
}

func writeOpenAIStreamChunk(w io.Writer, id string, created int64, model string, delta map[string]interface{}, finish interface{}, usage map[string]interface{}) {
	chunk := openAIStreamChunk{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   model,
		Choices: []openAIStreamChoice{{Index: 0, Delta: delta, FinishReason: finish}},
		Usage:   usage,
	}
	b, _ := json.Marshal(chunk)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
}

func mapFinishReason(reason string) string {
	switch reason {
	case "", "end_turn", "stop_sequence":
		return "stop"
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		return reason
	}
}

func writeOpenAIStreamToolCallStart(w io.Writer, id string, created int64, model string, index int, toolID string, name string) {
	delta := map[string]interface{}{
		"tool_calls": []map[string]interface{}{{
			"index": index,
			"id":    toolID,
			"type":  "function",
			"function": map[string]interface{}{
				"name":      name,
				"arguments": "",
			},
		}},
	}
	writeOpenAIStreamChunk(w, id, created, model, delta, nil, nil)
}

func writeResponsesStreamEvent(w io.Writer, event string, payload map[string]interface{}) {
	b, _ := json.Marshal(payload)
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
}

func writeOpenAIStreamToolCallArgs(w io.Writer, id string, created int64, model string, index int, partial string) {
	delta := map[string]interface{}{
		"tool_calls": []map[string]interface{}{{
			"index": index,
			"function": map[string]interface{}{
				"arguments": partial,
			},
		}},
	}
	writeOpenAIStreamChunk(w, id, created, model, delta, nil, nil)
}
