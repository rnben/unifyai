package translate

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"unifyai/internal/model"
)

// OpenAIToAnthropic converts an OpenAI-format response to an Anthropic-format response.
func OpenAIToAnthropic(resp *model.OpenAIResponse, modelStr string) *model.AnthropicResponse {
	out := &model.AnthropicResponse{
		ID:    resp.ID,
		Type:  "message",
		Role:  "assistant",
		Model: modelStr,
		Usage: model.AnthropicUsage{
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
		},
	}

	if len(resp.Choices) == 0 {
		out.StopReason = "end_turn"
		return out
	}

	choice := resp.Choices[0]
	out.StopReason = mapStopReason(choice.FinishReason)

	if choice.Message != nil {
		msg := choice.Message
		if msg.Content != nil {
			switch v := msg.Content.(type) {
			case string:
				if v != "" {
					out.Content = append(out.Content, model.ContentBlock{
						Type: "text",
						Text: v,
					})
				}
			case []interface{}:
				for _, raw := range v {
					data, err := json.Marshal(raw)
					if err != nil {
						continue
					}
					var oaiContent model.OpenAIContent
					if err := json.Unmarshal(data, &oaiContent); err != nil {
						continue
					}
					if oaiContent.Type == "text" {
						out.Content = append(out.Content, model.ContentBlock{
							Type: "text",
							Text: oaiContent.Text,
						})
					}
				}
			}
		}

		for _, tc := range msg.ToolCalls {
			input := map[string]any{}
			_ = json.Unmarshal([]byte(tc.Function.Arguments), &input)
			out.Content = append(out.Content, model.ContentBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Function.Name,
				Input: input,
			})
		}
	}

	return out
}

func mapStopReason(reason string) string {
	switch reason {
	case "stop":
		return "end_turn"
	case "tool_calls":
		return "tool_use"
	case "length":
		return "max_tokens"
	case "content_filter":
		return "end_turn"
	default:
		return reason
	}
}

// OpenAIToAnthropicError converts an OpenAI-style error into an Anthropic-style error body.
func OpenAIToAnthropicError(statusCode int, openAIErr string) string {
	errType := "api_error"
	if statusCode == 401 {
		errType = "authentication_error"
	} else if statusCode == 429 {
		errType = "rate_limit_error"
	} else if statusCode == 400 {
		errType = "invalid_request_error"
	}

	body := map[string]any{
		"type": "error",
		"error": map[string]string{
			"type":    errType,
			"message": fmt.Sprintf("Provider error: %s", openAIErr),
		},
	}
	data, _ := json.Marshal(body)
	return string(data)
}

// NewAnthropicResponse creates a minimal Anthropic response for testing/fallback.
func NewAnthropicResponse(text, modelStr string) *model.AnthropicResponse {
	return &model.AnthropicResponse{
		ID:    fmt.Sprintf("msg_%d", time.Now().UnixNano()),
		Type:  "message",
		Role:  "assistant",
		Model: modelStr,
		Content: []model.ContentBlock{
			{Type: "text", Text: text},
		},
		StopReason: "end_turn",
	}
}

// OpenAIToAnthropicRequest converts an OpenAI request to Anthropic format.
func OpenAIToAnthropicRequest(req *model.OpenAIRequest) *model.AnthropicRequest {
	anthropicReq := &model.AnthropicRequest{
		Model:     req.Model,
		MaxTokens: req.MaxTokens,
		Stream:    req.Stream,
	}

	if anthropicReq.MaxTokens == 0 {
		anthropicReq.MaxTokens = 4096
	}

	for _, msg := range req.Messages {
		am := model.AnthropicMessage{
			Role: msg.Role,
		}

		// Handle content.
		if msg.Content != nil {
			switch v := msg.Content.(type) {
			case string:
				am.Content = v
			case []interface{}:
				// Convert OpenAI content blocks to text.
				var text string
				for _, raw := range v {
					data, _ := json.Marshal(raw)
					var block model.OpenAIContent
					if json.Unmarshal(data, &block) == nil && block.Type == "text" {
						if text != "" {
							text += "\n"
						}
						text += block.Text
					}
				}
				am.Content = text
			}
		}

		// Handle tool results (user message with tool_call_id).
		if msg.Role == "tool" && msg.ToolCallID != "" {
			am.Role = "user"
			content := ""
			if msg.Content != nil {
				if s, ok := msg.Content.(string); ok {
					content = s
				}
			}
			am.Content = []model.ContentBlock{
				{
					Type:      "tool_result",
					ToolUseID: msg.ToolCallID,
					Content:   content,
				},
			}
		}

		// Handle tool calls in assistant messages.
		if len(msg.ToolCalls) > 0 {
			blocks := []model.ContentBlock{}
			if text, ok := am.Content.(string); ok && text != "" {
				blocks = append(blocks, model.ContentBlock{Type: "text", Text: text})
			}
			for _, tc := range msg.ToolCalls {
				input := map[string]any{}
				json.Unmarshal([]byte(tc.Function.Arguments), &input)
				blocks = append(blocks, model.ContentBlock{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Function.Name,
					Input: input,
				})
			}
			am.Content = blocks
		}

		anthropicReq.Messages = append(anthropicReq.Messages, am)
	}

	return anthropicReq
}

// AnthropicToOpenAIResponse converts an Anthropic response to OpenAI format.
func AnthropicToOpenAIResponse(resp *model.AnthropicResponse, modelStr string) *model.OpenAIResponse {
	openaiResp := &model.OpenAIResponse{
		ID:      resp.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   modelStr,
		Usage: model.OpenAIUsage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			TotalTokens:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
		},
	}

	choice := model.OpenAIChoice{
		Index: 0,
	}

	// Map stop reason.
	switch resp.StopReason {
	case "end_turn":
		choice.FinishReason = "stop"
	case "tool_use":
		choice.FinishReason = "tool_calls"
	case "max_tokens":
		choice.FinishReason = "length"
	default:
		choice.FinishReason = resp.StopReason
	}

	msg := &model.OpenAIMessage{
		Role: "assistant",
	}

	// Extract content and tool calls.
	var textParts []string
	var toolCalls []model.OpenAIToolCall
	for _, block := range resp.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				textParts = append(textParts, block.Text)
			}
		case "tool_use":
			args, _ := json.Marshal(block.Input)
			toolCalls = append(toolCalls, model.OpenAIToolCall{
				ID:   block.ID,
				Type: "function",
				Function: model.OpenAIFunctionCall{
					Name:      block.Name,
					Arguments: string(args),
				},
			})
		}
	}

	msg.Content = strings.Join(textParts, "\n")
	if len(toolCalls) > 0 {
		msg.ToolCalls = toolCalls
	}

	choice.Message = msg
	openaiResp.Choices = []model.OpenAIChoice{choice}

	return openaiResp
}

// AnthropicToOpenAIStreamConverter converts Anthropic SSE events to OpenAI SSE format.
type AnthropicToOpenAIStreamConverter struct {
	model    string
	id       string
	finished bool
}

// NewAnthropicToOpenAIStreamConverter creates a new stream converter.
func NewAnthropicToOpenAIStreamConverter(model string) *AnthropicToOpenAIStreamConverter {
	return &AnthropicToOpenAIStreamConverter{
		model: model,
		id:    fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
	}
}

// ConvertChunk converts an Anthropic SSE event to OpenAI SSE format.
func (c *AnthropicToOpenAIStreamConverter) ConvertChunk(data []byte) []string {
	var event map[string]any
	if err := json.Unmarshal(data, &event); err != nil {
		return nil
	}

	eventType, _ := event["type"].(string)

	switch eventType {
	case "message_start":
		msg, _ := event["message"].(map[string]any)
		c.id, _ = msg["id"].(string)
		chunk := model.OpenAIStreamChunk{
			ID:      c.id,
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   c.model,
			Choices: []model.OpenAIChoice{{
				Index: 0,
				Delta: &model.OpenAIMessage{
					Role: "assistant",
				},
			}},
		}
		data, _ := json.Marshal(chunk)
		return []string{fmt.Sprintf("data: %s\n\n", string(data))}

	case "content_block_delta":
		delta, _ := event["delta"].(map[string]any)
		text, _ := delta["text"].(string)
		if text != "" {
			chunk := model.OpenAIStreamChunk{
				ID:      c.id,
				Object:  "chat.completion.chunk",
				Created: time.Now().Unix(),
				Model:   c.model,
				Choices: []model.OpenAIChoice{{
					Index: 0,
					Delta: &model.OpenAIMessage{
						Content: text,
					},
				}},
			}
			data, _ := json.Marshal(chunk)
			return []string{fmt.Sprintf("data: %s\n\n", string(data))}
		}

	case "message_delta":
		delta, _ := event["delta"].(map[string]any)
		stopReason, _ := delta["stop_reason"].(string)
		finishReason := "stop"
		if stopReason == "tool_use" {
			finishReason = "tool_calls"
		} else if stopReason == "max_tokens" {
			finishReason = "length"
		}
		chunk := model.OpenAIStreamChunk{
			ID:      c.id,
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   c.model,
			Choices: []model.OpenAIChoice{{
				Index:        0,
				Delta:        &model.OpenAIMessage{},
				FinishReason: finishReason,
			}},
		}
		data, _ := json.Marshal(chunk)
		return []string{fmt.Sprintf("data: %s\n\n", string(data))}

	case "message_stop":
		c.finished = true
		return []string{"data: [DONE]\n\n"}
	}

	return nil
}
