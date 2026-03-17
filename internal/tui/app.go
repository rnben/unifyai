package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"unifyai/internal/config"
	"unifyai/internal/model"
	"unifyai/internal/proxy"
)

type screen int

const (
	screenProviderList screen = iota
	screenProviderForm
	screenModelMapping
	screenLogViewer
	screenChat
)

// App is the main TUI application model.
type App struct {
	cfg          *model.Config
	proxyServer  *proxy.Server
	serverRunning bool
	currentScreen screen
	width, height int
	err          string

	// Sub-models.
	providerList  *providerList
	providerForm  *providerForm
	modelMapping  *modelMapping
	logViewer     *LogViewer
	chat          *chatView
}

type logsUpdatedMsg struct{ logs []model.LogEntry }
type proxyStartedMsg struct{}
type proxyStoppedMsg struct{}
type proxyErrorMsg struct{ err error }

// NewApp creates a new TUI application.
func NewApp() *App {
	cfg, err := config.Load()
	if err != nil {
		cfg = &model.Config{
			ProxyPort:     8080,
			Providers:     []model.Provider{},
			ModelMappings: []model.ModelMapping{},
		}
	}

	srv := proxy.NewServer(cfg)

	app := &App{
		cfg:         cfg,
		proxyServer: srv,
		providerList: newProviderList(cfg.Providers),
		logViewer:    newLogViewer(),
	}

	srv.OnLogChange(func(logs []model.LogEntry) {
		// This is called from a goroutine, need to send a message.
	})

	return app
}

func (a *App) Init() tea.Cmd {
	return nil
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.logViewer.SetSize(msg.Width, a.height-6)
		return a, nil

	case tea.KeyMsg:
		return a.handleKeyPress(msg)

	case logsUpdatedMsg:
		a.logViewer.UpdateLogs(msg.logs)
		return a, nil

	case proxyStartedMsg:
		a.serverRunning = true
		a.err = ""
		// Start polling for logs.
		return a, a.pollLogs()
	case proxyStoppedMsg:
		a.serverRunning = false
		a.err = ""
		return a, nil
	case proxyErrorMsg:
		a.err = msg.err.Error()
		return a, nil
	}

	return a.updateSubModel(msg)
}

func (a *App) handleKeyPress(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Global keys.
	switch msg.String() {
	case "q", "ctrl+c":
		if a.currentScreen == screenProviderForm || a.currentScreen == screenModelMapping {
			// Let sub-models handle first.
			return a.updateSubModel(msg)
		}
		if a.serverRunning {
			a.proxyServer.Stop()
		}
		return a, tea.Quit

	case "esc":
		if a.currentScreen != screenProviderList {
			// Save mappings before exiting.
			if a.currentScreen == screenModelMapping && a.modelMapping != nil {
				a.cfg.ModelMappings = a.modelMapping.getMappings()
				config.Save(a.cfg)
			}
			a.currentScreen = screenProviderList
			a.providerForm = nil
			a.modelMapping = nil
			a.chat = nil
			return a, nil
		}

	// Navigation keys from provider list.
	case "a":
		if a.currentScreen == screenProviderList {
			a.currentScreen = screenProviderForm
			a.providerForm = newProviderForm(nil)
			return a, a.providerForm.Init()
		}
	case "e":
		if a.currentScreen == screenProviderList {
			p := a.providerList.selectedProvider()
			if p != nil {
				a.currentScreen = screenProviderForm
				a.providerForm = newProviderForm(p)
				return a, a.providerForm.Init()
			}
		}
	case "d":
		if a.currentScreen == screenProviderList {
			return a.deleteProvider()
		} else if a.currentScreen == screenModelMapping {
			return a.deleteMapping()
		}
	case "m":
		if a.currentScreen == screenProviderList {
			a.currentScreen = screenModelMapping
			a.modelMapping = newModelMapping(a.cfg.ModelMappings, a.cfg.Providers)
			return a, nil
		}
	case "l":
		if a.currentScreen == screenProviderList {
			a.currentScreen = screenLogViewer
			a.logViewer.UpdateLogs(a.proxyServer.GetLogs())
			return a, nil
		}
	case "c":
		if a.currentScreen == screenProviderList {
			a.currentScreen = screenChat
			a.chat = newChatView(a.cfg.ModelMappings, a.cfg.Providers, a.width, a.height)
			return a, nil
		}
	case "s":
		if a.currentScreen == screenProviderList {
			if a.serverRunning {
				return a.stopProxy()
			}
			return a.startProxy()
		}
	case "enter":
		if a.currentScreen == screenProviderForm {
			return a.saveProvider()
		}
	}

	// Delegate to sub-model.
	return a.updateSubModel(msg)
}

func (a *App) updateSubModel(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch a.currentScreen {
	case screenProviderList:
		_, cmd = a.providerList.Update(msg)
	case screenProviderForm:
		if a.providerForm != nil {
			_, cmd = a.providerForm.Update(msg)
		}
	case screenModelMapping:
		if a.modelMapping != nil {
			updated, c := a.modelMapping.Update(msg)
			if mm, ok := updated.(*modelMapping); ok {
				a.modelMapping = mm
			}
			cmd = c
		}
	case screenLogViewer:
		_, cmd = a.logViewer.Update(msg)
	case screenChat:
		if a.chat != nil {
			_, cmd = a.chat.Update(msg)
		}
	}
	return a, cmd
}

func (a *App) View() string {
	var b strings.Builder

	// Title.
	title := titleStyle.Render(" unifyai ")
	if a.serverRunning {
		title += statusOnlineStyle.Render(" ● ONLINE")
	} else {
		title += statusOfflineStyle.Render(" ● OFFLINE")
	}
	b.WriteString(title + "\n\n")

	// Screen title.
	screenTitles := map[screen]string{
		screenProviderList: "Providers",
		screenProviderForm: "Add/Edit Provider",
		screenModelMapping: "Model Mappings",
		screenLogViewer:    "Request Logs",
		screenChat:         "Chat",
	}
	b.WriteString(headerStyle.Render("▸ "+screenTitles[a.currentScreen]) + "\n\n")

	// Error display.
	if a.err != "" {
		b.WriteString(errorStyle.Render("Error: "+a.err) + "\n\n")
	}

	// Screen content.
	switch a.currentScreen {
	case screenProviderList:
		b.WriteString(a.providerList.View())
	case screenProviderForm:
		if a.providerForm != nil {
			b.WriteString(a.providerForm.View())
		}
	case screenModelMapping:
		if a.modelMapping != nil {
			b.WriteString(a.modelMapping.View())
		}
	case screenLogViewer:
		b.WriteString(a.logViewer.View())
	case screenChat:
		if a.chat != nil {
			b.WriteString(a.chat.View())
		}
	}

	// Help bar.
	b.WriteString("\n\n" + a.renderHelpBar() + "\n\n")

	// Status bar.
	b.WriteString(renderStatusBar(a.cfg, a.serverRunning))

	return b.String()
}

func (a *App) renderHelpBar() string {
	var keys []keyBinding
	switch a.currentScreen {
	case screenProviderList:
		keys = []keyBinding{
			{"a", "add"}, {"e", "edit"}, {"d", "delete"},
			{"m", "models"}, {"c", "chat"}, {"l", "logs"}, {"s", "start/stop"}, {"q", "quit"},
		}
	case screenProviderForm:
		keys = []keyBinding{
			{"tab", "next field"}, {"enter", "save"}, {"esc", "cancel"},
		}
	case screenModelMapping:
		keys = []keyBinding{
			{"a", "add"}, {"f", "fetch"}, {"d", "delete"}, {"esc", "back"},
		}
	case screenLogViewer:
		keys = []keyBinding{
			{"↑↓/jk", "scroll"}, {"esc", "back"},
		}
	case screenChat:
		keys = []keyBinding{
			{"enter", "send"}, {"pgup/dn", "scroll"}, {"/", "commands"}, {"esc", "back"},
		}
	}
	return renderHelp(keys)
}

// Actions.

func (a *App) saveProvider() (tea.Model, tea.Cmd) {
	if a.providerForm == nil {
		return a, nil
	}
	p := a.providerForm.toProvider()
	if p.Name == "" || p.APIKey == "" {
		a.err = "Name and API Key are required"
		return a, nil
	}

	if p.ID == "" {
		p.ID = config.NewID()
		a.cfg.Providers = append(a.cfg.Providers, p)
	} else {
		for i, existing := range a.cfg.Providers {
			if existing.ID == p.ID {
				a.cfg.Providers[i] = p
				break
			}
		}
	}

	if err := config.Save(a.cfg); err != nil {
		a.err = err.Error()
		return a, nil
	}

	a.providerList.setProviders(a.cfg.Providers)
	a.currentScreen = screenProviderList
	a.providerForm = nil
	a.err = ""
	return a, nil
}

func (a *App) deleteProvider() (tea.Model, tea.Cmd) {
	p := a.providerList.selectedProvider()
	if p == nil {
		return a, nil
	}

	newProviders := make([]model.Provider, 0, len(a.cfg.Providers)-1)
	for _, existing := range a.cfg.Providers {
		if existing.ID != p.ID {
			newProviders = append(newProviders, existing)
		}
	}
	a.cfg.Providers = newProviders

	// Also remove mappings for this provider.
	newMappings := make([]model.ModelMapping, 0)
	for _, m := range a.cfg.ModelMappings {
		if m.ProviderID != p.ID {
			newMappings = append(newMappings, m)
		}
	}
	a.cfg.ModelMappings = newMappings

	if err := config.Save(a.cfg); err != nil {
		a.err = err.Error()
		return a, nil
	}

	a.providerList.setProviders(a.cfg.Providers)
	return a, nil
}

func (a *App) deleteMapping() (tea.Model, tea.Cmd) {
	if a.modelMapping == nil || len(a.modelMapping.mappings) == 0 {
		return a, nil
	}
	idx := a.modelMapping.cursor
	if idx < 0 || idx >= len(a.modelMapping.mappings) {
		return a, nil
	}

	a.modelMapping.mappings = append(
		a.modelMapping.mappings[:idx],
		a.modelMapping.mappings[idx+1:]...,
	)
	a.cfg.ModelMappings = a.modelMapping.getMappings()

	if err := config.Save(a.cfg); err != nil {
		a.err = err.Error()
	}
	return a, nil
}

func (a *App) startProxy() (tea.Model, tea.Cmd) {
	// Reload config before starting.
	cfg, err := config.Load()
	if err != nil {
		a.err = err.Error()
		return a, nil
	}
	a.cfg = cfg
	a.proxyServer.ReloadConfig(cfg)

	go func() {
		if err := a.proxyServer.Start(); err != nil {
			// Server stopped (either error or intentional).
		}
	}()

	a.serverRunning = true
	a.err = ""
	return a, a.pollLogs()
}

func (a *App) stopProxy() (tea.Model, tea.Cmd) {
	a.proxyServer.Stop()
	a.serverRunning = false
	return a, nil
}

func (a *App) pollLogs() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
		return logsUpdatedMsg{logs: a.proxyServer.GetLogs()}
	})
}

// Run starts the TUI application.
func Run() error {
	app := NewApp()
	p := tea.NewProgram(app, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// RunNonInteractive starts the proxy in non-interactive mode.
func RunNonInteractive() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	srv := proxy.NewServer(cfg)

	port := cfg.ProxyPort
	fmt.Printf("unifyai listening on port %d\n\n", port)
	fmt.Printf("  OpenAI API:     http://localhost:%d/v1\n", port)
	fmt.Printf("                    POST /chat/completions\n")
	fmt.Printf("                    GET  /models\n\n")
	fmt.Printf("  Anthropic API:  http://localhost:%d/anthropic\n", port)
	fmt.Printf("                    POST /v1/messages\n")
	fmt.Printf("\nProviders: %d  |  Models: %d\n\n", len(cfg.Providers), len(cfg.ModelMappings))

	return srv.Start()
}
