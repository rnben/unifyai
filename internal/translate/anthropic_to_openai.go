package translate

import (
	"encoding/json"
	"fmt"

	"unifyai/internal/model"
)

// AnthropicToOpenAI converts an Anthropic-format request to an OpenAI-format request.
func AnthropicToOpenAI(req *model.AnthropicRequest) (*model.OpenAIRequest, error) {
	out := &model.OpenAIRequest{
		Model:     req.Model,
		Stream:    req.Stream,
		MaxTokens: req.MaxTokens,
	}

	// Handle system message: Anthropic has a separate "system" field,
	// OpenAI puts it as the first message with role "system".
	if req.System != nil {
		sysMsg := model.OpenAIMessage{Role: "system"}
		switch s := req.System.(type) {
		case string:
			sysMsg.Content = s
		case []interface{}:
			text := ""
			for _, block := range s {
				if b, ok := block.(map[string]interface{}); ok {
					if b["type"] == "text" {
						if t, ok := b["text"].(string); ok {
							text += t
						}
					}
				}
			}
			sysMsg.Content = text
		}
		out.Messages = append(out.Messages, sysMsg)
	}

	// Convert messages.
	for _, msg := range req.Messages {
		oaiMsg, err := convertMessage(msg)
		if err != nil {
			return nil, fmt.Errorf("converting message: %w", err)
		}
		out.Messages = append(out.Messages, oaiMsg...)
	}

	// Convert tools.
	for _, tool := range req.Tools {
		out.Tools = append(out.Tools, model.OpenAITool{
			Type: "function",
			Function: model.OpenAIFunctionDef{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  tool.InputSchema,
			},
		})
	}

	return out, nil
}

func convertMessage(msg model.AnthropicMessage) ([]model.OpenAIMessage, error) {
	switch v := msg.Content.(type) {
	case string:
		return []model.OpenAIMessage{{
			Role:    msg.Role,
			Content: v,
		}}, nil
	case []interface{}:
		return convertContentBlocks(msg.Role, v)
	default:
		return nil, fmt.Errorf("unexpected content type: %T", msg.Content)
	}
}

func convertContentBlocks(role string, blocks []interface{}) ([]model.OpenAIMessage, error) {
	// Separate tool_use blocks from regular content blocks.
	var toolCalls []model.OpenAIToolCall
	var contentParts []model.OpenAIContent

	for _, raw := range blocks {
		data, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}

		var block model.ContentBlock
		if err := json.Unmarshal(data, &block); err != nil {
			return nil, err
		}

		switch block.Type {
		case "text":
			contentParts = append(contentParts, model.OpenAIContent{
				Type: "text",
				Text: block.Text,
			})
		case "image":
			if block.Source != nil {
				url := fmt.Sprintf("data:%s;base64,%s", block.Source.MediaType, block.Source.Data)
				contentParts = append(contentParts, model.OpenAIContent{
					Type: "image_url",
					ImageURL: &model.OpenAIImageURL{URL: url},
				})
			}
		case "tool_use":
			args, err := json.Marshal(block.Input)
			if err != nil {
				return nil, err
			}
			toolCalls = append(toolCalls, model.OpenAIToolCall{
				ID:       block.ID,
				Type:     "function",
				Function: model.OpenAIFunctionCall{
					Name:      block.Name,
					Arguments: string(args),
				},
			})
		case "tool_result":
			// Tool results become separate messages with role "tool".
			var toolContent interface{}
			if block.Content != nil {
				if s, ok := block.Content.(string); ok {
					toolContent = s
				} else {
					// Could be array of content blocks; serialize as-is.
					toolContent = block.Content
				}
			}
			msgs := []model.OpenAIMessage{{
				Role:       "tool",
				Content:    toolContent,
				ToolCallID: block.ToolUseID,
			}}
			return msgs, nil
		}
	}

	msg := model.OpenAIMessage{Role: role}
	if len(contentParts) > 0 {
		msg.Content = contentParts
	}
	if len(toolCalls) > 0 {
		msg.Content = "" // OpenAI requires content to be empty or null when tool_calls present
		msg.ToolCalls = toolCalls
	}

	return []model.OpenAIMessage{msg}, nil
}
