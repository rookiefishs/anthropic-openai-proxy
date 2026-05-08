package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type OpenAIRequest struct {
	Model               string                   `json:"model"`
	Messages            []map[string]interface{} `json:"messages"`
	MaxTokens           *int                     `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                     `json:"max_completion_tokens,omitempty"`
	Temperature         interface{}              `json:"temperature,omitempty"`
	TopP                interface{}              `json:"top_p,omitempty"`
	Stop                interface{}              `json:"stop,omitempty"`
	Stream              bool                     `json:"stream,omitempty"`
	Tools               []map[string]interface{} `json:"tools,omitempty"`
	ToolChoice          interface{}              `json:"tool_choice,omitempty"`
}

type AnthropicRequest struct {
	Model         string                   `json:"model"`
	System        string                   `json:"system,omitempty"`
	Messages      []map[string]interface{} `json:"messages"`
	MaxTokens     int                      `json:"max_tokens"`
	Temperature   interface{}              `json:"temperature,omitempty"`
	TopP          interface{}              `json:"top_p,omitempty"`
	StopSequences interface{}              `json:"stop_sequences,omitempty"`
	Stream        bool                     `json:"stream,omitempty"`
	Tools         []map[string]interface{} `json:"tools,omitempty"`
	ToolChoice    interface{}              `json:"tool_choice,omitempty"`
}

type AnthropicResponse struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Role    string `json:"role"`
	Model   string `json:"model"`
	Content []struct {
		Type  string                 `json:"type"`
		Text  string                 `json:"text"`
		ID    string                 `json:"id"`
		Name  string                 `json:"name"`
		Input map[string]interface{} `json:"input"`
	} `json:"content"`
	StopReason   string      `json:"stop_reason"`
	StopSequence interface{} `json:"stop_sequence"`
	Usage        struct {
		InputTokens          int `json:"input_tokens"`
		OutputTokens         int `json:"output_tokens"`
		CacheReadInputTokens int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

type OpenAIToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function OpenAIFunctionCall `json:"function"`
}

type OpenAIFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type OpenAIResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Role      string           `json:"role"`
			Content   *string          `json:"content"`
			ToolCalls []OpenAIToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

type ResponsesRequest struct {
	Model               string                   `json:"model"`
	Input               interface{}              `json:"input"`
	Instructions        string                   `json:"instructions,omitempty"`
	MaxOutputTokens     *int                     `json:"max_output_tokens,omitempty"`
	MaxTokens           *int                     `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                     `json:"max_completion_tokens,omitempty"`
	Temperature         interface{}              `json:"temperature,omitempty"`
	TopP                interface{}              `json:"top_p,omitempty"`
	Stop                interface{}              `json:"stop,omitempty"`
	Stream              bool                     `json:"stream,omitempty"`
	Tools               []map[string]interface{} `json:"tools,omitempty"`
	ToolChoice          interface{}              `json:"tool_choice,omitempty"`
}

type ResponsesResponse struct {
	ID                string                   `json:"id"`
	Object            string                   `json:"object"`
	CreatedAt         int64                    `json:"created_at"`
	Status            string                   `json:"status"`
	Model             string                   `json:"model"`
	Output            []ResponsesOutputItem    `json:"output"`
	OutputText        string                   `json:"output_text"`
	Usage             ResponsesUsage           `json:"usage"`
	IncompleteDetails interface{}              `json:"incomplete_details"`
	Error             interface{}              `json:"error"`
	ParallelToolCalls bool                     `json:"parallel_tool_calls"`
	Metadata          map[string]interface{}   `json:"metadata,omitempty"`
	Temperature       interface{}              `json:"temperature,omitempty"`
	TopP              interface{}              `json:"top_p,omitempty"`
	ToolChoice        interface{}              `json:"tool_choice,omitempty"`
	Tools             []map[string]interface{} `json:"tools,omitempty"`
}

type ResponsesOutputItem struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Status    string                 `json:"status,omitempty"`
	Role      string                 `json:"role,omitempty"`
	Content   []ResponsesContentItem `json:"content,omitempty"`
	CallID    string                 `json:"call_id,omitempty"`
	Name      string                 `json:"name,omitempty"`
	Arguments string                 `json:"arguments,omitempty"`
}

type ResponsesContentItem struct {
	Type        string        `json:"type"`
	Text        string        `json:"text,omitempty"`
	Annotations []interface{} `json:"annotations,omitempty"`
}

type ResponsesUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

func (a *App) performChat(ctx context.Context, req OpenAIRequest) (OpenAIResponse, int, error) {
	anthropicReq, model, status, err := a.buildAnthropicRequest(req, false)
	if err != nil {
		return OpenAIResponse{}, status, err
	}

	upstream, status, err := a.callAnthropic(ctx, anthropicReq)
	if err != nil {
		return OpenAIResponse{}, status, err
	}
	return anthropicToOpenAI(upstream, model), http.StatusOK, nil
}

func (a *App) performResponse(ctx context.Context, req ResponsesRequest) (ResponsesResponse, int, error) {
	openAIReq, err := responsesToOpenAIRequest(req)
	if err != nil {
		return ResponsesResponse{}, http.StatusBadRequest, err
	}
	resp, status, err := a.performChat(ctx, openAIReq)
	if err != nil {
		return ResponsesResponse{}, status, err
	}
	return openAIToResponses(resp), http.StatusOK, nil
}

func responsesToOpenAIRequest(req ResponsesRequest) (OpenAIRequest, error) {
	messages, err := responsesInputToMessages(req.Input, req.Instructions)
	if err != nil {
		return OpenAIRequest{}, err
	}
	out := OpenAIRequest{
		Model:               req.Model,
		Messages:            messages,
		MaxTokens:           firstIntPtr(req.MaxOutputTokens, req.MaxTokens),
		MaxCompletionTokens: req.MaxCompletionTokens,
		Temperature:         req.Temperature,
		TopP:                req.TopP,
		Stop:                req.Stop,
		Stream:              req.Stream,
		Tools:               req.Tools,
		ToolChoice:          req.ToolChoice,
	}
	return out, nil
}

func firstIntPtr(items ...*int) *int {
	for _, item := range items {
		if item != nil {
			return item
		}
	}
	return nil
}

func responsesInputToMessages(input interface{}, instructions string) ([]map[string]interface{}, error) {
	var messages []map[string]interface{}
	if strings.TrimSpace(instructions) != "" {
		messages = append(messages, map[string]interface{}{
			"role":    "system",
			"content": instructions,
		})
	}

	switch v := input.(type) {
	case nil:
		return nil, errors.New("input is required")
	case string:
		messages = append(messages, map[string]interface{}{"role": "user", "content": v})
	case []interface{}:
		if len(v) == 0 {
			return nil, errors.New("input is required")
		}
		if looksLikeResponseContent(v) {
			messages = append(messages, map[string]interface{}{"role": "user", "content": responsesContentToOpenAIContent(v)})
			break
		}
		for _, item := range v {
			msg, ok := responseInputItemToMessage(item)
			if ok {
				messages = append(messages, msg)
			}
		}
	case map[string]interface{}:
		msg, ok := responseInputItemToMessage(v)
		if !ok {
			messages = append(messages, map[string]interface{}{"role": "user", "content": contentToPlainText(v)})
		} else {
			messages = append(messages, msg)
		}
	default:
		messages = append(messages, map[string]interface{}{"role": "user", "content": fmt.Sprint(v)})
	}

	if len(messages) == 0 || (len(messages) == 1 && messages[0]["role"] == "system") {
		return nil, errors.New("input is required")
	}
	return messages, nil
}

func looksLikeResponseContent(items []interface{}) bool {
	if len(items) == 0 {
		return false
	}
	first, ok := items[0].(map[string]interface{})
	if !ok {
		return false
	}
	typ, _ := first["type"].(string)
	return strings.HasPrefix(typ, "input_") || strings.HasPrefix(typ, "output_") || typ == "text" || typ == "image_url"
}

func responseInputItemToMessage(item interface{}) (map[string]interface{}, bool) {
	m, ok := item.(map[string]interface{})
	if !ok {
		return nil, false
	}
	typ, _ := m["type"].(string)
	role, _ := m["role"].(string)

	switch typ {
	case "message", "":
		if role == "" {
			role = "user"
		}
		if role == "assistant" {
			if content := responsesAssistantContentToAnthropic(m["content"]); len(content) > 0 {
				return map[string]interface{}{
					"role":               role,
					"anthropic_content":  content,
					"skip_content_merge": true,
				}, true
			}
		}
		return map[string]interface{}{
			"role":    role,
			"content": responsesContentToOpenAIContent(m["content"]),
		}, true
	case "function_call":
		return map[string]interface{}{
			"role": "assistant",
			"anthropic_content": []map[string]interface{}{
				responseFunctionCallToAnthropicToolUse(m),
			},
		}, true
	case "function_call_output":
		output := m["output"]
		if output == nil {
			output = m["content"]
		}
		return map[string]interface{}{
			"role": "user",
			"anthropic_content": []map[string]interface{}{{
				"type":        "tool_result",
				"tool_use_id": stringFromAny(m["call_id"], stringFromAny(m["id"], "")),
				"content":     contentToPlainText(output),
			}},
		}, true
	case "function_call_compat":
		args := jsonStringFromAny(m["arguments"])
		return map[string]interface{}{
			"role": "assistant",
			"tool_calls": []map[string]interface{}{{
				"id":   stringFromAny(m["call_id"], stringFromAny(m["id"], "")),
				"type": "function",
				"function": map[string]interface{}{
					"name":      stringFromAny(m["name"], ""),
					"arguments": args,
				},
			}},
		}, true
	}

	if role != "" {
		if role == "assistant" {
			if content := responsesAssistantContentToAnthropic(m["content"]); len(content) > 0 {
				return map[string]interface{}{
					"role":               role,
					"anthropic_content":  content,
					"skip_content_merge": true,
				}, true
			}
		}
		return map[string]interface{}{
			"role":    role,
			"content": responsesContentToOpenAIContent(m["content"]),
		}, true
	}
	return nil, false
}

func jsonStringFromAny(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "{}"
	case string:
		if strings.TrimSpace(x) == "" {
			return "{}"
		}
		return x
	case json.RawMessage:
		return string(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func responsesAssistantContentToAnthropic(content interface{}) []map[string]interface{} {
	items, ok := content.([]interface{})
	if !ok {
		return nil
	}
	var out []map[string]interface{}
	for _, item := range items {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		typ, _ := m["type"].(string)
		switch typ {
		case "output_text", "text":
			text := fmt.Sprint(m["text"])
			if text != "" {
				out = append(out, map[string]interface{}{"type": "text", "text": text})
			}
		case "function_call":
			out = append(out, responseFunctionCallToAnthropicToolUse(m))
		}
	}
	return out
}

func responseFunctionCallToAnthropicToolUse(m map[string]interface{}) map[string]interface{} {
	args := map[string]interface{}{}
	switch v := m["arguments"].(type) {
	case string:
		_ = json.Unmarshal([]byte(v), &args)
	case map[string]interface{}:
		args = v
	}
	return map[string]interface{}{
		"type":  "tool_use",
		"id":    stringFromAny(m["call_id"], stringFromAny(m["id"], "")),
		"name":  stringFromAny(m["name"], ""),
		"input": args,
	}
}

func responsesContentToOpenAIContent(content interface{}) interface{} {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		out := make([]interface{}, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				out = append(out, map[string]interface{}{"type": "text", "text": fmt.Sprint(item)})
				continue
			}
			typ, _ := m["type"].(string)
			switch typ {
			case "input_text", "output_text", "text":
				out = append(out, map[string]interface{}{"type": "text", "text": fmt.Sprint(m["text"])})
			case "input_image":
				if imageURL, ok := m["image_url"].(string); ok && imageURL != "" {
					out = append(out, map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": imageURL}})
				}
			default:
				out = append(out, m)
			}
		}
		return out
	default:
		return fmt.Sprint(v)
	}
}

func openAIToResponses(resp OpenAIResponse) ResponsesResponse {
	output := make([]ResponsesOutputItem, 0, 1)
	outputText := ""
	if len(resp.Choices) > 0 {
		msg := resp.Choices[0].Message
		if msg.Content != nil && *msg.Content != "" {
			outputText = *msg.Content
			output = append(output, ResponsesOutputItem{
				ID:     "msg_" + strconv.FormatInt(time.Now().UnixNano(), 36),
				Type:   "message",
				Status: "completed",
				Role:   "assistant",
				Content: []ResponsesContentItem{{
					Type:        "output_text",
					Text:        *msg.Content,
					Annotations: []interface{}{},
				}},
			})
		}
		for _, tc := range msg.ToolCalls {
			output = append(output, ResponsesOutputItem{
				ID:        tc.ID,
				Type:      "function_call",
				Status:    "completed",
				CallID:    tc.ID,
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			})
		}
	}
	return ResponsesResponse{
		ID:                strings.Replace(resp.ID, "chatcmpl-", "resp_", 1),
		Object:            "response",
		CreatedAt:         resp.Created,
		Status:            "completed",
		Model:             resp.Model,
		Output:            output,
		OutputText:        outputText,
		Usage:             ResponsesUsage{InputTokens: resp.Usage.PromptTokens, OutputTokens: resp.Usage.CompletionTokens, TotalTokens: resp.Usage.TotalTokens},
		IncompleteDetails: nil,
		Error:             nil,
		ParallelToolCalls: true,
	}
}

func stringFromAny(v interface{}, fallback string) string {
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	return fallback
}

func (a *App) buildAnthropicRequest(req OpenAIRequest, stream bool) (AnthropicRequest, string, int, error) {
	cfg := a.getConfig()
	if len(req.Messages) == 0 {
		return AnthropicRequest{}, "", http.StatusBadRequest, errors.New("messages is required")
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = cfg.DefaultModel
	}

	system, messages := openAIToAnthropicMessages(req.Messages)
	maxTokens := cfg.DefaultMaxTokens
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		maxTokens = *req.MaxTokens
	} else if req.MaxCompletionTokens != nil && *req.MaxCompletionTokens > 0 {
		maxTokens = *req.MaxCompletionTokens
	}

	anthropicReq := AnthropicRequest{
		Model:     model,
		System:    system,
		Messages:  messages,
		MaxTokens: maxTokens,
		Stream:    stream,
	}
	if req.Temperature != nil {
		anthropicReq.Temperature = req.Temperature
	}
	if req.TopP != nil {
		anthropicReq.TopP = req.TopP
	}
	if req.Stop != nil {
		anthropicReq.StopSequences = req.Stop
	}
	anthropicReq.Tools = openAIToolsToAnthropic(req.Tools)
	anthropicReq.ToolChoice = openAIToolChoiceToAnthropic(req.ToolChoice)
	return anthropicReq, model, http.StatusOK, nil
}

func openAIToAnthropicMessages(messages []map[string]interface{}) (string, []map[string]interface{}) {
	var systemParts []string
	var out []map[string]interface{}

	for _, msg := range messages {
		role, _ := msg["role"].(string)
		content := msg["content"]
		if role == "system" {
			systemParts = append(systemParts, contentToPlainText(content))
			continue
		}

		if role == "tool" || role == "function" {
			out = append(out, map[string]interface{}{
				"role": "user",
				"content": []map[string]interface{}{{
					"type":        "tool_result",
					"tool_use_id": toolCallIDFromMessage(msg),
					"content":     contentToPlainText(content),
				}},
			})
			continue
		}

		if anthropicContent, ok := msg["anthropic_content"].([]map[string]interface{}); ok && len(anthropicContent) > 0 {
			mappedRole := "user"
			if role == "assistant" {
				mappedRole = "assistant"
			}
			out = append(out, map[string]interface{}{
				"role":    mappedRole,
				"content": anthropicContent,
			})
			continue
		}

		mappedRole := "user"
		if role == "assistant" {
			mappedRole = "assistant"
		}

		out = append(out, map[string]interface{}{
			"role":    mappedRole,
			"content": contentToAnthropicContent(content),
		})
	}

	return strings.TrimSpace(strings.Join(nonEmpty(systemParts), "\n\n")), mergeConsecutiveRoles(out)
}

func toolCallIDFromMessage(msg map[string]interface{}) string {
	for _, key := range []string{"tool_call_id", "tool_use_id", "id"} {
		if v, ok := msg[key].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func contentToPlainText(content interface{}) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				parts = append(parts, fmt.Sprint(item))
				continue
			}
			if m["type"] == "text" {
				parts = append(parts, fmt.Sprint(m["text"]))
			}
		}
		return strings.Join(parts, "\n")
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func contentToAnthropicContent(content interface{}) interface{} {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []interface{}:
		blocks := make([]map[string]interface{}, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]interface{})
			if !ok {
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": fmt.Sprint(item)})
				continue
			}
			typ, _ := m["type"].(string)
			switch typ {
			case "text":
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": fmt.Sprint(m["text"])})
			case "image_url":
				if block, ok := convertImageURLBlock(m); ok {
					blocks = append(blocks, block)
				} else {
					blocks = append(blocks, map[string]interface{}{"type": "text", "text": "[unsupported image_url]"})
				}
			default:
				blocks = append(blocks, m)
			}
		}
		return blocks
	default:
		return fmt.Sprint(v)
	}
}

func convertImageURLBlock(m map[string]interface{}) (map[string]interface{}, bool) {
	imageURL := ""
	switch v := m["image_url"].(type) {
	case string:
		imageURL = v
	case map[string]interface{}:
		imageURL, _ = v["url"].(string)
	}
	if !strings.HasPrefix(imageURL, "data:") {
		return nil, false
	}

	comma := strings.Index(imageURL, ",")
	if comma < 0 {
		return nil, false
	}
	meta, data := imageURL[:comma], imageURL[comma+1:]
	mediaType := strings.TrimPrefix(strings.Split(meta, ";")[0], "data:")
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	if _, _, err := mime.ParseMediaType(mediaType); err != nil {
		return nil, false
	}

	return map[string]interface{}{
		"type": "image",
		"source": map[string]interface{}{
			"type":       "base64",
			"media_type": mediaType,
			"data":       data,
		},
	}, true
}

func mergeConsecutiveRoles(messages []map[string]interface{}) []map[string]interface{} {
	var merged []map[string]interface{}
	for _, msg := range messages {
		if len(merged) == 0 || merged[len(merged)-1]["role"] != msg["role"] {
			merged = append(merged, msg)
			continue
		}
		prev := merged[len(merged)-1]["content"]
		curr := msg["content"]
		merged[len(merged)-1]["content"] = mergeContent(prev, curr)
	}
	return merged
}

func mergeContent(a interface{}, b interface{}) interface{} {
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return as + "\n\n" + bs
	}

	var blocks []interface{}
	if arr, ok := a.([]map[string]interface{}); ok {
		for _, item := range arr {
			blocks = append(blocks, item)
		}
	} else {
		blocks = append(blocks, map[string]interface{}{"type": "text", "text": fmt.Sprint(a)})
	}

	if arr, ok := b.([]map[string]interface{}); ok {
		for _, item := range arr {
			blocks = append(blocks, item)
		}
	} else {
		blocks = append(blocks, map[string]interface{}{"type": "text", "text": fmt.Sprint(b)})
	}
	return blocks
}

func anthropicToOpenAI(resp AnthropicResponse, requestedModel string) OpenAIResponse {
	var text strings.Builder
	var toolCalls []OpenAIToolCall
	for _, item := range resp.Content {
		switch item.Type {
		case "text":
			text.WriteString(item.Text)
		case "tool_use":
			args, _ := json.Marshal(item.Input)
			toolCalls = append(toolCalls, OpenAIToolCall{
				ID:   item.ID,
				Type: "function",
				Function: OpenAIFunctionCall{
					Name:      item.Name,
					Arguments: string(args),
				},
			})
		default:
			if item.Text != "" {
				text.WriteString(item.Text)
			}
		}
	}

	finish := resp.StopReason
	if finish == "tool_use" {
		finish = "tool_calls"
	} else if finish == "" || finish == "end_turn" || finish == "stop_sequence" {
		finish = "stop"
	} else if finish == "max_tokens" {
		finish = "length"
	}

	id := resp.ID
	if id == "" {
		id = "chatcmpl-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}

	var out OpenAIResponse
	out.ID = id
	out.Object = "chat.completion"
	out.Created = time.Now().Unix()
	out.Model = requestedModel
	out.Choices = make([]struct {
		Index   int `json:"index"`
		Message struct {
			Role      string           `json:"role"`
			Content   *string          `json:"content"`
			ToolCalls []OpenAIToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	}, 1)
	out.Choices[0].Index = 0
	out.Choices[0].Message.Role = "assistant"
	content := text.String()
	if len(toolCalls) == 0 || content != "" {
		out.Choices[0].Message.Content = &content
	}
	if len(toolCalls) > 0 {
		out.Choices[0].Message.ToolCalls = toolCalls
	}
	out.Choices[0].FinishReason = finish
	out.Usage.PromptTokens = resp.Usage.InputTokens
	out.Usage.CompletionTokens = resp.Usage.OutputTokens
	out.Usage.TotalTokens = resp.Usage.InputTokens + resp.Usage.OutputTokens
	return out
}

func openAIToolsToAnthropic(tools []map[string]interface{}) []map[string]interface{} {
	if len(tools) == 0 {
		return nil
	}
	out := make([]map[string]interface{}, 0, len(tools))
	for _, tool := range tools {
		anthropicTool, ok := openAIToolToAnthropic(tool)
		if ok {
			out = append(out, anthropicTool)
		}
	}
	return out
}

func openAIToolToAnthropic(tool map[string]interface{}) (map[string]interface{}, bool) {
	toolType, _ := tool["type"].(string)
	switch toolType {
	case "function":
		fn, ok := tool["function"].(map[string]interface{})
		if !ok {
			fn = tool
		}
		name, _ := fn["name"].(string)
		if strings.TrimSpace(name) == "" {
			return nil, false
		}
		anthropicTool := map[string]interface{}{
			"name": name,
		}
		if desc, ok := fn["description"].(string); ok && desc != "" {
			anthropicTool["description"] = desc
		}
		if params, ok := firstPresent(fn, "parameters", "input_schema"); ok && params != nil {
			anthropicTool["input_schema"] = params
		} else {
			anthropicTool["input_schema"] = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
		}
		return anthropicTool, true
	case "":
		if _, ok := tool["name"].(string); ok {
			return openAIToolToAnthropic(withToolType(tool, "function"))
		}
	case "custom", "local_shell", "shell", "computer", "file_search":
		name := stringFromAny(tool["name"], toolType)
		if strings.TrimSpace(name) == "" {
			return nil, false
		}
		desc := stringFromAny(tool["description"], "")
		if desc == "" {
			desc = fmt.Sprintf("Client tool: %s", name)
		}
		schema, ok := firstPresent(tool, "parameters", "input_schema")
		if !ok || schema == nil {
			schema = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}, "additionalProperties": true}
		}
		return map[string]interface{}{
			"name":         name,
			"description":  desc,
			"input_schema": schema,
		}, true
	default:
		if name, ok := tool["name"].(string); ok && strings.TrimSpace(name) != "" {
			schema, ok := firstPresent(tool, "parameters", "input_schema")
			if !ok || schema == nil {
				schema = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}, "additionalProperties": true}
			}
			return map[string]interface{}{
				"name":         name,
				"description":  stringFromAny(tool["description"], fmt.Sprintf("Client tool: %s", name)),
				"input_schema": schema,
			}, true
		}
	}
	return nil, false
}

func withToolType(tool map[string]interface{}, typ string) map[string]interface{} {
	out := make(map[string]interface{}, len(tool)+1)
	for k, v := range tool {
		out[k] = v
	}
	out["type"] = typ
	out["function"] = tool
	return out
}

func firstPresent(m map[string]interface{}, keys ...string) (interface{}, bool) {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			return v, true
		}
	}
	return nil, false
}

func openAIToolChoiceToAnthropic(choice interface{}) interface{} {
	switch v := choice.(type) {
	case nil:
		return nil
	case string:
		switch v {
		case "auto":
			return map[string]interface{}{"type": "auto"}
		case "required":
			return map[string]interface{}{"type": "any"}
		case "none":
			return map[string]interface{}{"type": "none"}
		default:
			return nil
		}
	case map[string]interface{}:
		if typ, _ := v["type"].(string); typ == "function" {
			if fn, ok := v["function"].(map[string]interface{}); ok {
				if name, _ := fn["name"].(string); name != "" {
					return map[string]interface{}{"type": "tool", "name": name}
				}
			}
		}
		if name, _ := v["name"].(string); strings.TrimSpace(name) != "" {
			return map[string]interface{}{"type": "tool", "name": name}
		}
	}
	return nil
}

func nonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := strings.TrimSpace(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}
