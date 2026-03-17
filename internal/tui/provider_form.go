package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"unifyai/internal/model"
)

// providerForm handles adding/editing a provider.
type providerForm struct {
	inputs     []textinput.Model
	focusIndex int
	editing    *model.Provider // non-nil when editing existing provider
	formatIdx  int             // 0 = anthropic, 1 = openai
}

func newProviderForm(edit *model.Provider) *providerForm {
	fields := []string{"Name", "Base URL", "API Key"}
	inputs := make([]textinput.Model, len(fields))

	for i := range inputs {
		inputs[i] = textinput.New()
		inputs[i].CharLimit = 200
		inputs[i].Width = 50
	}

	inputs[0].Placeholder = "e.g., Anthropic, DeepSeek"
	inputs[1].Placeholder = "e.g., https://api.anthropic.com"
	inputs[2].Placeholder = "sk-..."
	inputs[2].EchoMode = textinput.EchoPassword

	pf := &providerForm{
		inputs:  inputs,
		editing: edit,
	}

	if edit != nil {
		inputs[0].SetValue(edit.Name)
		inputs[1].SetValue(edit.BaseURL)
		inputs[2].SetValue(edit.APIKey)
		if edit.Format == "openai" {
			pf.formatIdx = 1
		}
	}

	pf.inputs[0].Focus()
	return pf
}

func (pf *providerForm) Init() tea.Cmd { return textinput.Blink }

func (pf *providerForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "tab", "down":
			pf.focusIndex++
			if pf.focusIndex > 3 { // 3 inputs + 1 format toggle
				pf.focusIndex = 0
			}
			return pf, pf.updateFocus()
		case "shift+tab", "up":
			pf.focusIndex--
			if pf.focusIndex < 0 {
				pf.focusIndex = 3
			}
			return pf, pf.updateFocus()
		case "left", "right":
			if pf.focusIndex == 3 {
				if pf.formatIdx == 0 {
					pf.formatIdx = 1
				} else {
					pf.formatIdx = 0
				}
			}
		}
	}

	// Update the focused input.
	if pf.focusIndex < len(pf.inputs) {
		var cmd tea.Cmd
		pf.inputs[pf.focusIndex], cmd = pf.inputs[pf.focusIndex].Update(msg)
		return pf, cmd
	}

	return pf, nil
}

func (pf *providerForm) updateFocus() tea.Cmd {
	cmds := make([]tea.Cmd, len(pf.inputs))
	for i := range pf.inputs {
		if i == pf.focusIndex {
			cmds[i] = pf.inputs[i].Focus()
		} else {
			pf.inputs[i].Blur()
		}
	}
	return tea.Batch(cmds...)
}

func (pf *providerForm) View() string {
	labels := []string{"Name", "Base URL", "API Key"}
	var b strings.Builder

	b.WriteString(headerStyle.Render("Provider Details") + "\n\n")

	for i, input := range pf.inputs {
		cursor := " "
		if pf.focusIndex == i {
			cursor = "▸"
		}
		b.WriteString(mutedStyle.Render(cursor+" "+labels[i]+": ") + "\n")
		b.WriteString(input.View() + "\n\n")
	}

	// Format selector.
	formatCursor := "  "
	anthropicStyle := normalItemStyle
	openaiStyle := normalItemStyle
	if pf.focusIndex == 3 {
		formatCursor = "▸ "
	}
	if pf.formatIdx == 0 {
		anthropicStyle = selectedItemStyle
	} else {
		openaiStyle = selectedItemStyle
	}

	b.WriteString(mutedStyle.Render(formatCursor+"Format: "))
	b.WriteString(anthropicStyle.Render("[Anthropic] "))
	b.WriteString(openaiStyle.Render("[OpenAI]"))
	b.WriteString("\n\n")

	b.WriteString(mutedStyle.Render("Tab: next field │ Enter: save │ Esc: cancel"))
	return b.String()
}

func (pf *providerForm) toProvider() model.Provider {
	format := "anthropic"
	if pf.formatIdx == 1 {
		format = "openai"

		// Ensure base URL ends with /v1 for OpenAI providers.
		baseURL := pf.inputs[1].Value()
		if !strings.HasSuffix(baseURL, "/v1") {
			baseURL = strings.TrimRight(baseURL, "/") + "/v1"
			pf.inputs[1].SetValue(baseURL)
		}
	}

	p := model.Provider{
		Name:    pf.inputs[0].Value(),
		BaseURL: strings.TrimRight(pf.inputs[1].Value(), "/"),
		APIKey:  pf.inputs[2].Value(),
		Format:  format,
		Enabled: true,
	}

	if pf.editing != nil {
		p.ID = pf.editing.ID
	}

	return p
}
