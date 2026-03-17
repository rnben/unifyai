package proxy

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"unifyai/internal/model"
	"unifyai/internal/translate"
)

// Handler handles incoming /v1/messages requests.
type Handler struct {
	cfg      *model.Config
	passthru *AnthropicPassthrough
	bridge   *OpenAIBridge
	onLog    func(model.LogEntry)
}

// NewHandler creates a new request handler.
func NewHandler(cfg *model.Config, onLog func(model.LogEntry)) *Handler {
	return &Handler{
		cfg:      cfg,
		passthru: NewAnthropicPassthrough(),
		bridge:   NewOpenAIBridge(),
		onLog:    onLog,
	}
}

// UpdateConfig updates the handler's config.
func (h *Handler) UpdateConfig(cfg *model.Config) {
	h.cfg = cfg
}

// HandleMessages handles POST /v1/messages.
func (h *Handler) HandleMessages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	start := time.Now()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var req model.AnthropicRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	// Route to the correct provider.
	router := NewRouter(h.cfg)
	route, err := router.Resolve(req.Model)
	if err != nil {
		writeAnthropicError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	providerName := route.Provider.Name
	log.Printf("Routing model %q to provider %q (format: %s)", req.Model, providerName, route.Provider.Format)

	if route.Provider.Format == "anthropic" {
		h.handleAnthropicPassthrough(w, r, route.Provider, body, &req, start, providerName)
	} else {
		h.handleOpenAIBridge(w, r, route.Provider, &req, start, providerName)
	}
}

func (h *Handler) handleAnthropicPassthrough(w http.ResponseWriter, r *http.Request, provider *model.Provider, body []byte, req *model.AnthropicRequest, start time.Time, providerName string) {
	if req.Stream {
		h.handleAnthropicPassthroughStream(w, r.Context(), provider, body, req, start, providerName)
		return
	}

	resp, err := h.passthru.Handle(r.Context(), provider, body, false)
	if err != nil {
		h.logRequest(req.Model, providerName, "/anthropic/v1/messages", http.StatusBadGateway, time.Since(start))
		writeAnthropicError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	h.logRequest(req.Model, providerName, "/anthropic/v1/messages", resp.StatusCode, time.Since(start))
	copyResponse(w, resp)
}

func (h *Handler) handleAnthropicPassthroughStream(w http.ResponseWriter, ctx context.Context, provider *model.Provider, body []byte, req *model.AnthropicRequest, start time.Time, providerName string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAnthropicError(w, http.StatusInternalServerError, "api_error", "streaming not supported")
		return
	}

	httpReq, err := newPassthroughRequest(ctx, provider, body, true)
	if err != nil {
		writeAnthropicError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		h.logRequest(req.Model, providerName, "/anthropic/v1/messages", http.StatusBadGateway, time.Since(start))
		writeAnthropicError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		writeAnthropicError(w, resp.StatusCode, "api_error", string(respBody))
		return
	}

	h.logRequest(req.Model, providerName, "/anthropic/v1/messages", http.StatusOK, time.Since(start))

	// Proxy SSE stream directly.
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
	}
}

func (h *Handler) handleOpenAIBridge(w http.ResponseWriter, r *http.Request, provider *model.Provider, req *model.AnthropicRequest, start time.Time, providerName string) {
	if req.Stream {
		h.handleOpenAIStream(w, r.Context(), provider, req, start, providerName)
		return
	}

	anthropicResp, statusCode, err := h.bridge.Handle(r.Context(), provider, req)
	if err != nil {
		h.logRequest(req.Model, providerName, "/anthropic/v1/messages", statusCode, time.Since(start))
		writeAnthropicError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	h.logRequest(req.Model, providerName, "/anthropic/v1/messages", http.StatusOK, time.Since(start))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(anthropicResp)
}

func (h *Handler) handleOpenAIStream(w http.ResponseWriter, ctx context.Context, provider *model.Provider, req *model.AnthropicRequest, start time.Time, providerName string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAnthropicError(w, http.StatusInternalServerError, "api_error", "streaming not supported")
		return
	}

	h.logRequest(req.Model, providerName, "/anthropic/v1/messages", http.StatusOK, time.Since(start))

	err := h.bridge.HandleStream(ctx, provider, req, func(event string) error {
		_, err := w.Write([]byte(event))
		if err != nil {
			return err
		}
		flusher.Flush()
		return nil
	})

	if err != nil {
		// Stream error - send error event.
		errEvent := translate.ConvertOpenAIErrorToSSE(http.StatusBadGateway, err.Error())
		w.Write([]byte(errEvent))
		flusher.Flush()
	}
}

func (h *Handler) logRequest(modelName, provider, path string, statusCode int, duration time.Duration) {
	if h.onLog == nil {
		return
	}
	h.onLog(model.LogEntry{
		Timestamp:  time.Now(),
		Method:     "POST",
		Path:       path,
		Model:      modelName,
		Provider:   provider,
		StatusCode: statusCode,
		Duration:   duration.Round(time.Millisecond).String(),
	})
}

func writeAnthropicError(w http.ResponseWriter, statusCode int, errType, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]any{
		"type": "error",
		"error": map[string]string{
			"type":    errType,
			"message": message,
		},
	})
}

func copyResponse(w http.ResponseWriter, resp *http.Response) {
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if resp.Body != nil {
		io.Copy(w, resp.Body)
	}
}

func newPassthroughRequest(ctx context.Context, provider *model.Provider, body []byte, stream bool) (*http.Request, error) {
	url := provider.BaseURL + "/v1/messages"
	req, err := newHTTPRequest(ctx, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", provider.APIKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	return req, nil
}

func newHTTPRequest(ctx context.Context, url string, body []byte) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		r = strings.NewReader(string(body))
	}
	return http.NewRequestWithContext(ctx, http.MethodPost, url, r)
}

// ExtractTextFromResponse extracts the text content from an AnthropicResponse.
func ExtractTextFromResponse(resp *model.AnthropicResponse) string {
	for _, block := range resp.Content {
		if block.Type == "text" && block.Text != "" {
			return block.Text
		}
	}
	return ""
}

func readSSEStream(body io.Reader, onChunk func(data []byte) error) error {
	scanner := bufio.NewScanner(body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		if err := onChunk([]byte(data)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// MarshalAnthropicRequest exports the marshal helper.
func MarshalAnthropicRequest(req *model.AnthropicRequest) ([]byte, error) {
	return json.Marshal(req)
}
