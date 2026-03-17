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

	"unifyai/internal/model"
	"unifyai/internal/translate"
)

// OpenAIBridge translates between Anthropic and OpenAI formats.
type OpenAIBridge struct {
	client *http.Client
}

func NewOpenAIBridge() *OpenAIBridge {
	return &OpenAIBridge{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

// Handle converts the Anthropic request to OpenAI, sends it, and converts the response back.
func (ob *OpenAIBridge) Handle(ctx context.Context, provider *model.Provider, anthropicReq *model.AnthropicRequest) (*model.AnthropicResponse, int, error) {
	openaiReq, err := translate.AnthropicToOpenAI(anthropicReq)
	if err != nil {
		return nil, 0, fmt.Errorf("translating request: %w", err)
	}

	body, err := json.Marshal(openaiReq)
	if err != nil {
		return nil, 0, fmt.Errorf("marshaling OpenAI request: %w", err)
	}

	url := provider.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("creating OpenAI request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.APIKey)

	resp, err := ob.client.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("sending to OpenAI provider: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("reading OpenAI response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("OpenAI provider error (%d): %s", resp.StatusCode, string(respBody))
	}

	var openaiResp model.OpenAIResponse
	if err := json.Unmarshal(respBody, &openaiResp); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("parsing OpenAI response: %w", err)
	}

	anthropicResp := translate.OpenAIToAnthropic(&openaiResp, anthropicReq.Model)
	return anthropicResp, resp.StatusCode, nil
}

// HandleStream converts and proxies streaming requests.
func (ob *OpenAIBridge) HandleStream(ctx context.Context, provider *model.Provider, anthropicReq *model.AnthropicRequest, onEvent func(event string) error) error {
	openaiReq, err := translate.AnthropicToOpenAI(anthropicReq)
	if err != nil {
		return fmt.Errorf("translating request: %w", err)
	}
	openaiReq.Stream = true

	body, err := json.Marshal(openaiReq)
	if err != nil {
		return fmt.Errorf("marshaling OpenAI request: %w", err)
	}

	url := provider.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.APIKey)
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := ob.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("sending to provider: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		errMsg := translate.ConvertOpenAIErrorToSSE(resp.StatusCode, string(respBody))
		return onEvent(errMsg)
	}

	converter := translate.NewStreamConverter("", anthropicReq.Model)
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}

		events, err := converter.ConvertChunk([]byte(data))
		if err != nil {
			continue // skip malformed chunks
		}
		for _, event := range events {
			if err := onEvent(event); err != nil {
				return err
			}
		}
	}

	// Send final ping.
	if err := onEvent(converter.FinalPing()); err != nil {
		return err
	}

	return scanner.Err()
}

// MarshalAnthropicRequest is a helper to serialize an Anthropic request.
func (ob *OpenAIBridge) marshalAnthropicRequest(req *model.AnthropicRequest) ([]byte, error) {
	return json.Marshal(req)
}
