package translate

import (
	"encoding/json"
	"fmt"
	"time"

	"unifyai/internal/model"
)

// StreamConverter converts OpenAI SSE chunks to Anthropic SSE events.
type StreamConverter struct {
	messageID    string
	model        string
	inputTokens  int
	outputTokens int
	contentIndex int
	toolIndex    int
	toolCallIDs  map[int]string
	toolNames    map[int]string
	started      bool
}

func NewStreamConverter(messageID, modelStr string) *StreamConverter {
	return &StreamConverter{
		messageID:   messageID,
		model:       modelStr,
		toolCallIDs: make(map[int]string),
		toolNames:   make(map[int]string),
	}
}

// ConvertChunk takes an OpenAI SSE chunk and returns Anthropic SSE events.
func (sc *StreamConverter) ConvertChunk(chunkData []byte) ([]string, error) {
	var chunk model.OpenAIStreamChunk
	if err := json.Unmarshal(chunkData, &chunk); err != nil {
		return nil, fmt.Errorf("parsing OpenAI chunk: %w", err)
	}

	if chunk.ID != "" && sc.messageID == "" {
		sc.messageID = chunk.ID
	}

	var events []string

	// Send message_start on first chunk.
	if !sc.started {
		sc.started = true
		events = append(events, sc.messageStartEvent())
	}

	if len(chunk.Choices) == 0 {
		return events, nil
	}

	choice := chunk.Choices[0]
	delta := choice.Delta

	if delta == nil {
		// Final chunk with finish_reason.
		if choice.FinishReason != "" {
			events = append(events, sc.messageDeltaEvent(choice.FinishReason))
			events = append(events, sc.messageStopEvent())
		}
		return events, nil
	}

	// Handle content from delta.
	if delta.Content != nil {
		switch v := delta.Content.(type) {
		case string:
			if v != "" {
				events = append(events, sc.contentBlockStartEvent("text"))
				events = append(events, sc.textDeltaEvent(v))
			}
		}
	}

	// Handle tool calls from delta.
	for _, tc := range delta.ToolCalls {
		idx := tc.Index
		if tc.ID != "" {
			sc.toolCallIDs[idx] = tc.ID
		}
		if tc.Function.Name != "" {
			sc.toolNames[idx] = tc.Function.Name
			events = append(events, sc.toolUseBlockStartEvent(idx, tc.ID, tc.Function.Name))
		}
		if tc.Function.Arguments != "" {
			events = append(events, sc.toolUseDeltaEvent(idx, tc.Function.Arguments))
		}
	}

	// If this is the last chunk, send stop events.
	if choice.FinishReason != "" {
		// Close any open tool_use blocks.
		for range sc.toolCallIDs {
			events = append(events, sc.contentBlockStopEvent())
		}
		events = append(events, sc.messageDeltaEvent(choice.FinishReason))
		events = append(events, sc.messageStopEvent())
	}

	return events, nil
}

func (sc *StreamConverter) messageStartEvent() string {
	event := map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            sc.messageID,
			"type":          "message",
			"role":          "assistant",
			"content":       []any{},
			"model":         sc.model,
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]int{
				"input_tokens":  sc.inputTokens,
				"output_tokens": 0,
			},
		},
	}
	return formatSSE("message_start", event)
}

func (sc *StreamConverter) contentBlockStartEvent(blockType string) string {
	sc.contentIndex++
	event := map[string]any{
		"type":  "content_block_start",
		"index": sc.contentIndex - 1,
		"content_block": map[string]any{
			"type": blockType,
			"text": "",
		},
	}
	return formatSSE("content_block_start", event)
}

func (sc *StreamConverter) textDeltaEvent(text string) string {
	event := map[string]any{
		"type":  "content_block_delta",
		"index": sc.contentIndex - 1,
		"delta": map[string]string{
			"type": "text_delta",
			"text": text,
		},
	}
	return formatSSE("content_block_delta", event)
}

func (sc *StreamConverter) toolUseBlockStartEvent(idx int, id, name string) string {
	event := map[string]any{
		"type":  "content_block_start",
		"index": idx,
		"content_block": map[string]any{
			"type":  "tool_use",
			"id":    id,
			"name":  name,
			"input": map[string]any{},
		},
	}
	return formatSSE("content_block_start", event)
}

func (sc *StreamConverter) toolUseDeltaEvent(idx int, argsPartial string) string {
	event := map[string]any{
		"type":  "content_block_delta",
		"index": idx,
		"delta": map[string]string{
			"type":         "input_json_delta",
			"partial_json": argsPartial,
		},
	}
	return formatSSE("content_block_delta", event)
}

func (sc *StreamConverter) contentBlockStopEvent() string {
	event := map[string]any{
		"type":  "content_block_stop",
		"index": sc.contentIndex - 1,
	}
	sc.contentIndex--
	return formatSSE("content_block_stop", event)
}

func (sc *StreamConverter) messageDeltaEvent(finishReason string) string {
	stopReason := mapStopReason(finishReason)
	event := map[string]any{
		"type": "message_delta",
		"delta": map[string]any{
			"stop_reason":   stopReason,
			"stop_sequence": nil,
		},
		"usage": map[string]int{
			"output_tokens": sc.outputTokens,
		},
	}
	return formatSSE("message_delta", event)
}

func (sc *StreamConverter) messageStopEvent() string {
	return formatSSE("message_stop", map[string]string{"type": "message_stop"})
}

// FinalPing returns the final ping/pong event to end the stream.
func (sc *StreamConverter) FinalPing() string {
	return formatSSE("ping", map[string]string{"type": "ping"})
}

func formatSSE(eventType string, data any) string {
	b, _ := json.Marshal(data)
	return fmt.Sprintf("event: %s\ndata: %s\n\n", eventType, string(b))
}

// ConvertOpenAIErrorToSSE converts an error into Anthropic SSE error events.
func ConvertOpenAIErrorToSSE(statusCode int, message string) string {
	errType := "api_error"
	if statusCode == 401 {
		errType = "authentication_error"
	} else if statusCode == 429 {
		errType = "rate_limit_error"
	}

	errorEvent := map[string]any{
		"type": "error",
		"error": map[string]string{
			"type":    errType,
			"message": message,
		},
	}
	b, _ := json.Marshal(errorEvent)
	return fmt.Sprintf("event: error\ndata: %s\n\n", string(b))
}

// timeNow provides testability.
var timeNow = time.Now
