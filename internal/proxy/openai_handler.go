package proxy

import (
	"bufio"
	"bytes"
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

// HandleChatCompletions handles POST /v1/chat/completions (OpenAI format).
func (h *Handler) HandleChatCompletions(w http.ResponseWriter, r *http.Request) {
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

	var openaiReq model.OpenAIRequest
	if err := json.Unmarshal(body, &openaiReq); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("Invalid JSON: %v", err))
		return
	}

	// Route to the correct provider.
	router := NewRouter(h.cfg)
	route, err := router.Resolve(openaiReq.Model)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	providerName := route.Provider.Name
	log.Printf("[OpenAI] Routing model %q to provider %q (format: %s)", openaiReq.Model, providerName, route.Provider.Format)

	if route.Provider.Format == "openai" {
		h.handleOpenAIPassthrough(w, r.Context(), route.Provider, body, &openaiReq, start, providerName)
	} else {
		h.handleOpenAIToAnthropic(w, r.Context(), route.Provider, &openaiReq, start, providerName)
	}
}

// handleOpenAIPassthrough forwards OpenAI requests directly to OpenAI providers.
func (h *Handler) handleOpenAIPassthrough(w http.ResponseWriter, ctx context.Context, provider *model.Provider, body []byte, req *model.OpenAIRequest, start time.Time, providerName string) {
	if req.Stream {
		h.handleOpenAIPassthroughStream(w, ctx, provider, body, start, providerName)
		return
	}

	url := provider.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		h.logRequest(req.Model, providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.APIKey)

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		h.logRequest(req.Model, providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.logRequest(req.Model, providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	h.logRequest(req.Model, providerName, "/v1/chat/completions", resp.StatusCode, time.Since(start))

	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)
}

func (h *Handler) handleOpenAIPassthroughStream(w http.ResponseWriter, ctx context.Context, provider *model.Provider, body []byte, start time.Time, providerName string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeOpenAIError(w, http.StatusInternalServerError, "api_error", "streaming not supported")
		return
	}

	url := provider.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.APIKey)
	httpReq.Header.Set("Accept", "text/event-stream")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		h.logRequest("", providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()

	h.logRequest("", providerName, "/v1/chat/completions", resp.StatusCode, time.Since(start))

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
	}
}

// handleOpenAIToAnthropic converts OpenAI request to Anthropic format for Anthropic providers.
func (h *Handler) handleOpenAIToAnthropic(w http.ResponseWriter, ctx context.Context, provider *model.Provider, openaiReq *model.OpenAIRequest, start time.Time, providerName string) {
	anthropicReq := translate.OpenAIToAnthropicRequest(openaiReq)

	if openaiReq.Stream {
		h.handleOpenAIToAnthropicStream(w, ctx, provider, anthropicReq, openaiReq.Model, start, providerName)
		return
	}

	body, err := json.Marshal(anthropicReq)
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "api_error", err.Error())
		return
	}

	url := provider.BaseURL + "/v1/messages"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", provider.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		h.logRequest(openaiReq.Model, providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	if resp.StatusCode != http.StatusOK {
		h.logRequest(openaiReq.Model, providerName, "/v1/chat/completions", resp.StatusCode, time.Since(start))
		writeOpenAIError(w, resp.StatusCode, "api_error", string(respBody))
		return
	}

	var anthropicResp model.AnthropicResponse
	if err := json.Unmarshal(respBody, &anthropicResp); err != nil {
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}

	openaiResp := translate.AnthropicToOpenAIResponse(&anthropicResp, openaiReq.Model)
	h.logRequest(openaiReq.Model, providerName, "/v1/chat/completions", http.StatusOK, time.Since(start))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(openaiResp)
}

func (h *Handler) handleOpenAIToAnthropicStream(w http.ResponseWriter, ctx context.Context, provider *model.Provider, anthropicReq *model.AnthropicRequest, modelName string, start time.Time, providerName string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeOpenAIError(w, http.StatusInternalServerError, "api_error", "streaming not supported")
		return
	}

	body, err := json.Marshal(anthropicReq)
	if err != nil {
		writeOpenAIError(w, http.StatusInternalServerError, "api_error", err.Error())
		return
	}

	url := provider.BaseURL + "/v1/messages"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", provider.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("Accept", "text/event-stream")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		h.logRequest(modelName, providerName, "/v1/chat/completions", http.StatusBadGateway, time.Since(start))
		writeOpenAIError(w, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		writeOpenAIError(w, resp.StatusCode, "api_error", string(respBody))
		return
	}

	h.logRequest(modelName, providerName, "/v1/chat/completions", http.StatusOK, time.Since(start))

	converter := translate.NewAnthropicToOpenAIStreamConverter(modelName)
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			fmt.Fprintf(w, "data: [DONE]\n\n")
			flusher.Flush()
			break
		}
		events := converter.ConvertChunk([]byte(data))
		for _, event := range events {
			fmt.Fprintf(w, "%s", event)
			flusher.Flush()
		}
	}
}

// HandleModels handles GET /v1/models (OpenAI format).
func (h *Handler) HandleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	type modelInfo struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Created int64  `json:"created"`
		OwnedBy string `json:"owned_by"`
	}

	models := make([]modelInfo, 0, len(h.cfg.ModelMappings))
	for _, m := range h.cfg.ModelMappings {
		ownedBy := "unifyai"
		for _, p := range h.cfg.Providers {
			if p.ID == m.ProviderID {
				ownedBy = p.Name
				break
			}
		}
		models = append(models, modelInfo{
			ID:      m.ModelName,
			Object:  "model",
			Created: time.Now().Unix(),
			OwnedBy: ownedBy,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"object": "list",
		"data":   models,
	})
}

func writeOpenAIError(w http.ResponseWriter, statusCode int, errType, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"type":    errType,
			"message": message,
		},
	})
}
