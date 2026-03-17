package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"unifyai/internal/model"
)

// AnthropicPassthrough forwards requests directly to an Anthropic-format provider.
type AnthropicPassthrough struct {
	client *http.Client
}

func NewAnthropicPassthrough() *AnthropicPassthrough {
	return &AnthropicPassthrough{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

// Handle forwards the Anthropic request and returns the response.
func (ap *AnthropicPassthrough) Handle(ctx context.Context, provider *model.Provider, body []byte, stream bool) (*http.Response, error) {
	url := provider.BaseURL + "/v1/messages"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("creating passthrough request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", provider.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}

	resp, err := ap.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("forwarding to Anthropic: %w", err)
	}

	// Wrap the response body to ensure it's readable once.
	if resp.Body != nil {
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading Anthropic response: %w", err)
		}
		resp.Body = io.NopCloser(bytes.NewReader(data))
	}

	return resp, nil
}

// HandleStream is a convenience wrapper that returns response and logs via callback.
func (ap *AnthropicPassthrough) HandleStream(ctx context.Context, provider *model.Provider, req *model.AnthropicRequest, onChunk func(data []byte) error) error {
	// For passthrough, we just proxy raw SSE.
	url := provider.BaseURL + "/v1/messages"

	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", provider.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := ap.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return readSSEStream(resp.Body, onChunk)
}
