package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"unifyai/internal/model"
	"unifyai/internal/proxy"
)

type chatState int

const (
	chatStateSelect chatState = iota
	chatStateChatting
	chatStateModelList
)

type chatMessage struct {
	role string
	text string
}

type chatView struct {
	mappings    []model.ModelMapping
	providers   map[string]*model.Provider
	providerFmt string
	messages    []chatMessage
	vp          viewport.Model
	input       textinput.Model
	state       chatState
	selectedIdx int
	width       int
	height      int
	err         string
	thinking    bool

	// Search.
	searchQuery string
	searchInput textinput.Model
	searching   bool
}

type chatResponseMsg struct {
	text string
	err  error
}

func lastModelPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".unifyai", "last_model")
}

func saveLastModel(modelName string) {
	path := lastModelPath()
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(modelName), 0o600)
}

func loadLastModel() string {
	data, err := os.ReadFile(lastModelPath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func newChatView(mappings []model.ModelMapping, providers []model.Provider, width, height int) *chatView {
	provMap := make(map[string]*model.Provider)
	for i := range providers {
		p := &providers[i]
		provMap[p.ID] = p
	}

	input := textinput.New()
	input.Placeholder = "Type a message... (/model, /models, /help)"
	input.Width = width - 4
	input.CharLimit = 4096

	searchInput := textinput.New()
	searchInput.Placeholder = "Search models..."
	searchInput.Width = 40

	vp := viewport.New(width-2, 1) // placeholder, real size set below

	cv := &chatView{
		mappings:    mappings,
		providers:   provMap,
		vp:          vp,
		input:       input,
		state:       chatStateSelect,
		selectedIdx: 0,
		width:       width,
		height:      height,
		searchInput: searchInput,
	}

	// Auto-select last used model.
	if last := loadLastModel(); last != "" {
		for i, m := range mappings {
			if m.ModelName == last {
				cv.selectedIdx = i
				break
			}
		}
	}

	return cv
}

// viewportHeight returns the viewport height based on current state.
func (c *chatView) viewportHeight() int {
	// Reserve space: header(1) + model line(1) + separator(1) + input(3) + status(1) = 7
	reserved := 7
	h := c.height - reserved
	if h < 3 {
		h = 3
	}
	return h
}

func (c *chatView) resizeViewport() {
	h := c.viewportHeight()
	c.vp.Width = c.width - 2
	c.vp.Height = h
}

// filteredMappings returns mappings matching the search query.
func (c *chatView) filteredMappings() []int {
	if c.searchQuery == "" {
		indices := make([]int, len(c.mappings))
		for i := range indices {
			indices[i] = i
		}
		return indices
	}
	q := strings.ToLower(c.searchQuery)
	var indices []int
	for i, m := range c.mappings {
		providerName := ""
		if p, ok := c.providers[m.ProviderID]; ok {
			providerName = p.Name
		}
		if strings.Contains(strings.ToLower(m.ModelName), q) ||
			strings.Contains(strings.ToLower(providerName), q) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (c *chatView) currentMapping() (model.ModelMapping, bool) {
	filtered := c.filteredMappings()
	if c.selectedIdx >= 0 && c.selectedIdx < len(filtered) {
		return c.mappings[filtered[c.selectedIdx]], true
	}
	return model.ModelMapping{}, false
}

func (c *chatView) Init() tea.Cmd { return nil }

func (c *chatView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.width = msg.Width
		c.height = msg.Height
		c.input.Width = msg.Width - 4
		c.resizeViewport()
		c.vp.SetContent(c.renderMessages())
		return c, nil

	case tea.KeyMsg:
		return c.handleKey(msg)

	case chatResponseMsg:
		c.thinking = false
		if msg.err != nil {
			c.err = msg.err.Error()
			c.messages = append(c.messages, chatMessage{role: "assistant", text: "Error: " + msg.err.Error()})
		} else {
			c.messages = append(c.messages, chatMessage{role: "assistant", text: msg.text})
		}
		c.vp.SetContent(c.renderMessages())
		c.vp.GotoBottom()
		return c, nil
	}

	return c, nil
}

func (c *chatView) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch c.state {
	case chatStateSelect:
		return c.handleSelectKey(msg)
	case chatStateModelList:
		return c.handleModelListKey(msg)
	default:
		return c.handleChatKey(msg)
	}
}

func (c *chatView) handleSelectKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if c.searching {
		return c.updateSearch(msg)
	}

	filtered := c.filteredMappings()

	switch msg.String() {
	case "/":
		c.searching = true
		c.searchInput.Focus()
		return c, textinput.Blink
	case "up", "k":
		if c.selectedIdx > 0 {
			c.selectedIdx--
		}
	case "down", "j":
		if c.selectedIdx < len(filtered)-1 {
			c.selectedIdx++
		}
	case "enter":
		if len(filtered) > 0 && c.selectedIdx < len(filtered) {
			m := c.mappings[filtered[c.selectedIdx]]
			if p, ok := c.providers[m.ProviderID]; ok {
				c.providerFmt = p.Format
			}
			saveLastModel(m.ModelName)
			c.state = chatStateChatting
			c.resizeViewport()
			c.input.Focus()
			return c, textinput.Blink
		}
	}
	return c, nil
}

func (c *chatView) handleModelListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if c.searching {
		return c.updateSearch(msg)
	}

	filtered := c.filteredMappings()

	switch msg.String() {
	case "esc":
		c.state = chatStateChatting
		c.searchQuery = ""
		c.searchInput.SetValue("")
		c.resizeViewport()
		c.input.Focus()
		return c, textinput.Blink
	case "/":
		c.searching = true
		c.searchInput.Focus()
		return c, textinput.Blink
	case "up", "k":
		if c.selectedIdx > 0 {
			c.selectedIdx--
		}
	case "down", "j":
		if c.selectedIdx < len(filtered)-1 {
			c.selectedIdx++
		}
	case "enter":
		if len(filtered) > 0 && c.selectedIdx < len(filtered) {
			m := c.mappings[filtered[c.selectedIdx]]
			if p, ok := c.providers[m.ProviderID]; ok {
				c.providerFmt = p.Format
			}
			saveLastModel(m.ModelName)
			c.state = chatStateChatting
			c.searchQuery = ""
			c.searchInput.SetValue("")
			c.resizeViewport()
			c.vp.SetContent(c.renderMessages())
			c.vp.GotoBottom()
			c.input.Focus()
			return c, textinput.Blink
		}
	}
	return c, nil
}

func (c *chatView) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		c.searching = false
		c.searchInput.Blur()
		c.searchQuery = ""
		c.searchInput.SetValue("")
		c.selectedIdx = 0
		return c, nil
	case "enter":
		c.searching = false
		c.searchInput.Blur()
		c.selectedIdx = 0
		return c, nil
	}

	var cmd tea.Cmd
	c.searchInput, cmd = c.searchInput.Update(msg)
	c.searchQuery = c.searchInput.Value()
	filtered := c.filteredMappings()
	if c.selectedIdx >= len(filtered) {
		c.selectedIdx = len(filtered) - 1
	}
	if c.selectedIdx < 0 {
		c.selectedIdx = 0
	}
	return c, cmd
}

func (c *chatView) handleChatKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		if c.input.Value() == "" {
			return c, nil
		}
		text := c.input.Value()

		// Handle slash commands.
		if strings.HasPrefix(text, "/") {
			return c.handleCommand(text)
		}

		// Send message.
		c.messages = append(c.messages, chatMessage{role: "user", text: text})
		c.input.SetValue("")
		c.err = ""
		c.thinking = true
		c.vp.SetContent(c.renderMessages())
		c.vp.GotoBottom()
		return c, c.sendMessage(text)

	// Scroll viewport - only when not typing in input.
	case "pgup":
		c.vp.HalfViewUp()
		return c, nil
	case "pgdown":
		c.vp.HalfViewDown()
		return c, nil
	case "home":
		c.vp.GotoTop()
		return c, nil
	case "end":
		c.vp.GotoBottom()
		return c, nil
	}

	// Update input for all other keys.
	var cmd tea.Cmd
	c.input, cmd = c.input.Update(msg)
	return c, cmd
}

func (c *chatView) handleCommand(text string) (tea.Model, tea.Cmd) {
	cmd := strings.TrimSpace(text)
	c.messages = append(c.messages, chatMessage{role: "user", text: text})
	c.input.SetValue("")
	c.vp.SetContent(c.renderMessages())

	switch {
	case cmd == "/help":
		help := "Commands:\n" +
			"  /model        - Switch model\n" +
			"  /models       - Browse all models\n" +
			"  /help         - Show this help\n\n" +
			"Scrolling:\n" +
			"  PgUp/PgDn     - Scroll history\n" +
			"  Home/End      - Jump to top/bottom"
		c.messages = append(c.messages, chatMessage{role: "assistant", text: help})
		c.vp.SetContent(c.renderMessages())
		c.vp.GotoBottom()
		return c, nil

	case cmd == "/model":
		c.state = chatStateSelect
		c.searchQuery = ""
		c.searchInput.SetValue("")
		c.selectedIdx = 0
		return c, nil

	case cmd == "/models":
		c.state = chatStateModelList
		c.searchQuery = ""
		c.searchInput.SetValue("")
		c.selectedIdx = 0
		return c, nil

	default:
		c.messages = append(c.messages, chatMessage{role: "assistant", text: "Unknown command. Type /help for help."})
		c.vp.SetContent(c.renderMessages())
		c.vp.GotoBottom()
		return c, nil
	}
}

func (c *chatView) sendMessage(text string) tea.Cmd {
	return func() tea.Msg {
		m, ok := c.currentMapping()
		if !ok {
			return chatResponseMsg{err: fmt.Errorf("no model selected")}
		}
		p, ok := c.providers[m.ProviderID]
		if !ok {
			return chatResponseMsg{err: fmt.Errorf("provider not found")}
		}

		msgs := make([]model.AnthropicMessage, 0, len(c.messages))
		for _, m := range c.messages {
			msgs = append(msgs, model.AnthropicMessage{
				Role:    m.role,
				Content: m.text,
			})
		}

		req := &model.AnthropicRequest{
			Model:     m.ModelName,
			MaxTokens: 4096,
			Messages:  msgs,
		}

		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		if p.Format == "anthropic" {
			return c.sendAnthropicRequest(ctx, p, req)
		}
		return c.sendOpenAIRequest(ctx, p, req)
	}
}

func (c *chatView) sendAnthropicRequest(ctx context.Context, p *model.Provider, req *model.AnthropicRequest) tea.Msg {
	body, err := json.Marshal(req)
	if err != nil {
		return chatResponseMsg{err: err}
	}

	url := p.BaseURL + "/v1/messages"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return chatResponseMsg{err: err}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return chatResponseMsg{err: err}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return chatResponseMsg{err: err}
	}

	if resp.StatusCode != http.StatusOK {
		return chatResponseMsg{err: fmt.Errorf("API error (%d): %s", resp.StatusCode, string(respBody))}
	}

	var anthropicResp model.AnthropicResponse
	if err := json.Unmarshal(respBody, &anthropicResp); err != nil {
		return chatResponseMsg{err: err}
	}

	text := proxy.ExtractTextFromResponse(&anthropicResp)
	return chatResponseMsg{text: text}
}

func (c *chatView) sendOpenAIRequest(ctx context.Context, p *model.Provider, req *model.AnthropicRequest) tea.Msg {
	bridge := proxy.NewOpenAIBridge()
	resp, _, err := bridge.Handle(ctx, p, req)
	if err != nil {
		return chatResponseMsg{err: err}
	}

	text := proxy.ExtractTextFromResponse(resp)
	return chatResponseMsg{text: text}
}

func (c *chatView) View() string {
	switch c.state {
	case chatStateSelect:
		return c.renderModelSelect(false)
	case chatStateModelList:
		return c.renderModelSelect(true)
	default:
		return c.renderChat()
	}
}

func (c *chatView) renderModelSelect(isBrowser bool) string {
	if len(c.mappings) == 0 {
		return mutedStyle.Render("No model mappings configured.\nPress 'm' from the provider list to add mappings.")
	}

	var b strings.Builder
	if isBrowser {
		b.WriteString(headerStyle.Render("Browse Models") + "\n\n")
	} else {
		b.WriteString(headerStyle.Render("Select a Model") + "\n\n")
	}

	// Search bar.
	if c.searching {
		b.WriteString(mutedStyle.Render("/") + c.searchInput.View() + "\n\n")
	} else if c.searchQuery != "" {
		b.WriteString(mutedStyle.Render("/" + c.searchQuery) + "\n\n")
	}

	filtered := c.filteredMappings()

	if len(filtered) == 0 {
		b.WriteString(mutedStyle.Render("  No models match search."))
		b.WriteString("\n\n" + mutedStyle.Render("/: search │ Esc: back"))
		return b.String()
	}

	lastModel := loadLastModel()

	for displayIdx, modelIdx := range filtered {
		m := c.mappings[modelIdx]
		providerName := "unknown"
		if p, ok := c.providers[m.ProviderID]; ok {
			providerName = p.Name
		}

		marker := ""
		if m.ModelName == lastModel {
			marker = successStyle.Render(" ◆ last")
		}

		line := fmt.Sprintf("  %-40s %s%s", m.ModelName, mutedStyle.Render("("+providerName+")"), marker)
		if displayIdx == c.selectedIdx {
			b.WriteString(selectedItemStyle.Render("▸ "+line[2:]) + "\n")
		} else {
			b.WriteString(normalItemStyle.Render(line) + "\n")
		}
	}

	b.WriteString("\n" + mutedStyle.Render(fmt.Sprintf("Showing %d/%d", len(filtered), len(c.mappings))))
	b.WriteString("\n" + mutedStyle.Render("/: search │ Enter: select │ Esc: back"))
	return b.String()
}

func (c *chatView) renderChat() string {
	var b strings.Builder

	// Model header.
	m, _ := c.currentMapping()
	providerName := "unknown"
	if p, ok := c.providers[m.ProviderID]; ok {
		providerName = p.Name
	}
	b.WriteString(chatModelStyle.Render(fmt.Sprintf("  %s (%s)", m.ModelName, providerName)) + "\n")
	b.WriteString(mutedStyle.Render(strings.Repeat("─", min(c.width-2, 60))) + "\n")

	// Error.
	if c.err != "" {
		b.WriteString(errorStyle.Render("  "+c.err) + "\n")
	}

	// Viewport with messages.
	b.WriteString(c.vp.View() + "\n")

	// Thinking.
	if c.thinking {
		b.WriteString(chatThinkingStyle.Render("  Thinking...") + "\n")
	}

	// Input.
	b.WriteString(c.input.View())
	return b.String()
}

func (c *chatView) renderMessages() string {
	if len(c.messages) == 0 {
		return mutedStyle.Render("  Start typing to chat...\n  Type /help for commands")
	}

	var b strings.Builder
	for _, msg := range c.messages {
		switch msg.role {
		case "user":
			b.WriteString(userMsgStyle.Render("  You:") + "\n")
			b.WriteString("  " + chatMsgTextStyle.Render(msg.text) + "\n\n")
		case "assistant":
			b.WriteString(assistantMsgStyle.Render("  Assistant:") + "\n")
			// Indent assistant text.
			for _, line := range strings.Split(msg.text, "\n") {
				b.WriteString("  " + chatMsgTextStyle.Render(line) + "\n")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
