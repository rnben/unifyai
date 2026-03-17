package proxy

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"unifyai/internal/config"
	"unifyai/internal/model"
)

// Server manages the HTTP proxy server.
type Server struct {
	cfg      *model.Config
	mu       sync.RWMutex
	httpSrv  *http.Server
	handler  *Handler
	logs     []model.LogEntry
	logMu    sync.Mutex
	onChange func([]model.LogEntry)
}

// NewServer creates a new proxy server.
func NewServer(cfg *model.Config) *Server {
	s := &Server{
		cfg:  cfg,
		logs: []model.LogEntry{},
	}
	s.handler = NewHandler(cfg, s.recordLog)
	return s
}

// OnLogChange sets a callback for when new logs arrive.
func (s *Server) OnLogChange(fn func([]model.LogEntry)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = fn
}

// GetLogs returns a copy of current logs.
func (s *Server) GetLogs() []model.LogEntry {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	out := make([]model.LogEntry, len(s.logs))
	copy(out, s.logs)
	return out
}

func (s *Server) recordLog(entry model.LogEntry) {
	s.logMu.Lock()
	s.logs = append(s.logs, entry)
	if len(s.logs) > 500 {
		s.logs = s.logs[len(s.logs)-500:]
	}
	logs := make([]model.LogEntry, len(s.logs))
	copy(logs, s.logs)
	s.logMu.Unlock()

	s.mu.RLock()
	fn := s.onChange
	s.mu.RUnlock()
	if fn != nil {
		fn(logs)
	}
}

// Start starts the proxy server.
func (s *Server) Start() error {
	mux := http.NewServeMux()

	// OpenAI-compatible API (base: /v1).
	mux.HandleFunc("/v1/chat/completions", s.handler.HandleChatCompletions)
	mux.HandleFunc("/v1/models", s.handler.HandleModels)

	// Anthropic-compatible API (base: /anthropic).
	mux.HandleFunc("/anthropic/v1/messages", s.handler.HandleMessages)

	s.mu.Lock()
	s.httpSrv = &http.Server{
		Addr:    fmt.Sprintf(":%d", s.cfg.ProxyPort),
		Handler: mux,
	}
	s.mu.Unlock()

	log.Printf("Proxy server starting on port %d", s.cfg.ProxyPort)
	if err := s.httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}

// Stop gracefully stops the proxy server.
func (s *Server) Stop() error {
	s.mu.Lock()
	srv := s.httpSrv
	s.httpSrv = nil
	s.mu.Unlock()

	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// ReloadConfig updates the config used by the proxy.
func (s *Server) ReloadConfig(cfg *model.Config) {
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	s.handler.UpdateConfig(cfg)
}

// Config returns the current config.
func (s *Server) Config() *model.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// ReloadFromDisk reloads config from disk.
func (s *Server) ReloadFromDisk() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s.ReloadConfig(cfg)
	return nil
}
