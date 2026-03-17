package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"unifyai/internal/model"
	"unifyai/internal/proxy"
)

type mappingState int

const (
	mappingStateList mappingState = iota
	mappingStateAdd
	mappingStatePickProvider
	mappingStatePickModel
)

// modelMapping handles model-to-provider mapping management.
type modelMapping struct {
	mappings       []model.ModelMapping
	providers      []model.Provider
	cursor         int
	state          mappingState
	inputs         []textinput.Model
	focusIdx       int

	// Fetch models flow.
	fetchProviderIdx int
	fetchedModels    []proxy.ModelInfo
	fetchedProvider  *model.Provider
	fetchLoading     bool
	fetchErr         string
	modelCursor      int
	selectedModels   map[int]bool // index -> selected
	searchQuery      string
	searchInput      textinput.Model
	searching        bool
}

// filteredIndices returns indices of models matching the search query.
func (mm *modelMapping) filteredIndices() []int {
	if mm.searchQuery == "" {
		indices := make([]int, len(mm.fetchedModels))
		for i := range indices {
			indices[i] = i
		}
		return indices
	}
	q := strings.ToLower(mm.searchQuery)
	var indices []int
	for i, m := range mm.fetchedModels {
		if strings.Contains(strings.ToLower(m.ID), q) ||
			strings.Contains(strings.ToLower(m.Name), q) {
			indices = append(indices, i)
		}
	}
	return indices
}

type modelsFetchedMsg struct {
	models []proxy.ModelInfo
	err    error
}

func newModelMapping(mappings []model.ModelMapping, providers []model.Provider) *modelMapping {
	return &modelMapping{
		mappings:  mappings,
		providers: providers,
	}
}

func (mm *modelMapping) Init() tea.Cmd { return nil }

func (mm *modelMapping) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch mm.state {
		case mappingStateList:
			return mm.updateList(msg)
		case mappingStateAdd:
			return mm.updateForm(msg)
		case mappingStatePickProvider:
			return mm.updatePickProvider(msg)
		case mappingStatePickModel:
			return mm.updatePickModel(msg)
		}
	case modelsFetchedMsg:
		mm.fetchLoading = false
		if msg.err != nil {
			mm.fetchErr = msg.err.Error()
			mm.state = mappingStateList
		} else {
			mm.fetchedModels = msg.models
			mm.modelCursor = 0
			mm.selectedModels = make(map[int]bool)
			mm.searchQuery = ""
			mm.searchInput = textinput.New()
			mm.searchInput.Placeholder = "Search models..."
			mm.searchInput.Width = 40
			mm.state = mappingStatePickModel
		}
		return mm, nil
	}
	return mm, nil
}

func (mm *modelMapping) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if mm.cursor > 0 {
			mm.cursor--
		}
	case "down", "j":
		if mm.cursor < len(mm.mappings)-1 {
			mm.cursor++
		}
	case "a":
		mm.state = mappingStateAdd
		mm.inputs = make([]textinput.Model, 2)
		mm.inputs[0] = textinput.New()
		mm.inputs[0].Placeholder = "Model name (e.g., claude-sonnet-4-6-20250514)"
		mm.inputs[0].Width = 50
		mm.inputs[0].Focus()

		mm.inputs[1] = textinput.New()
		mm.inputs[1].Placeholder = "Provider ID (paste from provider list)"
		mm.inputs[1].Width = 50
		return mm, textinput.Blink
	case "f":
		// Show provider picker for fetch.
		if len(mm.providers) > 0 {
			mm.state = mappingStatePickProvider
			mm.fetchProviderIdx = 0
			mm.fetchErr = ""
		}
	}
	return mm, nil
}

func (mm *modelMapping) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		mm.state = mappingStateList
		return mm, nil
	case "tab":
		mm.focusIdx++
		if mm.focusIdx > 1 {
			mm.focusIdx = 0
		}
		return mm, mm.updateInputFocus()
	case "enter":
		mm.state = mappingStateList
		if mm.inputs[0].Value() != "" && mm.inputs[1].Value() != "" {
			mm.mappings = append(mm.mappings, model.ModelMapping{
				ModelName:  mm.inputs[0].Value(),
				ProviderID: mm.inputs[1].Value(),
			})
		}
		return mm, nil
	}

	if mm.focusIdx < len(mm.inputs) {
		var cmd tea.Cmd
		mm.inputs[mm.focusIdx], cmd = mm.inputs[mm.focusIdx].Update(msg)
		return mm, cmd
	}
	return mm, nil
}

func (mm *modelMapping) updatePickProvider(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		mm.state = mappingStateList
		return mm, nil
	case "up", "k":
		if mm.fetchProviderIdx > 0 {
			mm.fetchProviderIdx--
		}
	case "down", "j":
		if mm.fetchProviderIdx < len(mm.providers)-1 {
			mm.fetchProviderIdx++
		}
	case "enter":
		p := mm.providers[mm.fetchProviderIdx]
		if !p.Enabled {
			mm.fetchErr = "Provider is disabled"
			return mm, nil
		}
		mm.fetchedProvider = &p
		mm.fetchLoading = true
		mm.fetchErr = ""
		return mm, mm.fetchModelsCmd(&p)
	}
	return mm, nil
}

func (mm *modelMapping) updatePickModel(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if mm.searching {
		return mm.updateSearch(msg)
	}

	filtered := mm.filteredIndices()

	switch msg.String() {
	case "esc":
		mm.state = mappingStateList
		return mm, nil
	case "/":
		mm.searching = true
		mm.searchInput.Focus()
		return mm, textinput.Blink
	case "up", "k":
		if mm.modelCursor > 0 {
			mm.modelCursor--
		}
	case "down", "j":
		if mm.modelCursor < len(filtered)-1 {
			mm.modelCursor++
		}
	case " ":
		// Toggle selection.
		if len(filtered) > 0 && mm.modelCursor < len(filtered) {
			idx := filtered[mm.modelCursor]
			mm.selectedModels[idx] = !mm.selectedModels[idx]
		}
	case "enter":
		// Add all selected models as mappings.
		if mm.fetchedProvider != nil {
			for idx, selected := range mm.selectedModels {
				if selected {
					m := mm.fetchedModels[idx]
					mm.mappings = append(mm.mappings, model.ModelMapping{
						ModelName:  m.ID,
						ProviderID: mm.fetchedProvider.ID,
					})
				}
			}
		}
		mm.state = mappingStateList
		return mm, nil
	}
	return mm, nil
}

func (mm *modelMapping) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		mm.searching = false
		mm.searchInput.Blur()
		mm.searchQuery = ""
		mm.searchInput.SetValue("")
		mm.modelCursor = 0
		return mm, nil
	case "enter":
		mm.searching = false
		mm.searchInput.Blur()
		mm.modelCursor = 0
		return mm, nil
	}

	var cmd tea.Cmd
	mm.searchInput, cmd = mm.searchInput.Update(msg)
	mm.searchQuery = mm.searchInput.Value()
	// Reset cursor if it's out of bounds after filtering.
	filtered := mm.filteredIndices()
	if mm.modelCursor >= len(filtered) {
		mm.modelCursor = len(filtered) - 1
	}
	if mm.modelCursor < 0 {
		mm.modelCursor = 0
	}
	return mm, cmd
}

func (mm *modelMapping) fetchModelsCmd(p *model.Provider) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		models, err := proxy.FetchModels(ctx, p)
		return modelsFetchedMsg{models: models, err: err}
	}
}

func (mm *modelMapping) updateInputFocus() tea.Cmd {
	cmds := make([]tea.Cmd, len(mm.inputs))
	for i := range mm.inputs {
		if i == mm.focusIdx {
			cmds[i] = mm.inputs[i].Focus()
		} else {
			mm.inputs[i].Blur()
		}
	}
	return tea.Batch(cmds...)
}

func (mm *modelMapping) View() string {
	switch mm.state {
	case mappingStateAdd:
		return mm.viewForm()
	case mappingStatePickProvider:
		return mm.viewPickProvider()
	case mappingStatePickModel:
		return mm.viewPickModel()
	default:
		return mm.viewList()
	}
}

func (mm *modelMapping) viewList() string {
	if len(mm.mappings) == 0 {
		out := mutedStyle.Render("No model mappings.") + "\n"
		out += mutedStyle.Render("Press 'a' to add manually, 'f' to fetch from API.") + "\n\n"
		out += mutedStyle.Render("Provider IDs:")
		for _, p := range mm.providers {
			out += fmt.Sprintf("\n  %s %s (%s)", mutedStyle.Render(p.ID[:8]+"..."), p.Name, p.Format)
		}
		return out
	}

	var b strings.Builder
	for i, m := range mm.mappings {
		providerName := "unknown"
		for _, p := range mm.providers {
			if p.ID == m.ProviderID {
				providerName = p.Name
				break
			}
		}
		line := fmt.Sprintf("  %-40s → %s", m.ModelName, providerName)
		if i == mm.cursor {
			b.WriteString(selectedItemStyle.Render("▸"+line[1:]) + "\n")
		} else {
			b.WriteString(normalItemStyle.Render(line) + "\n")
		}
	}

	b.WriteString("\n" + mutedStyle.Render("Available providers:"))
	for _, p := range mm.providers {
		b.WriteString(fmt.Sprintf("\n  %s %s (%s)", keyStyle.Render(p.ID[:8]+"..."), p.Name, p.Format))
	}

	if mm.fetchErr != "" {
		b.WriteString("\n\n" + errorStyle.Render("Fetch error: "+mm.fetchErr))
	}

	return b.String()
}

func (mm *modelMapping) viewForm() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render("Add Model Mapping") + "\n\n")

	for i, input := range mm.inputs {
		cursor := " "
		if mm.focusIdx == i {
			cursor = "▸"
		}
		labels := []string{"Model Name", "Provider ID"}
		b.WriteString(mutedStyle.Render(cursor+" "+labels[i]+": ") + "\n")
		b.WriteString(input.View() + "\n\n")
	}

	b.WriteString(mutedStyle.Render("Tab: next │ Enter: save │ Esc: cancel"))
	return b.String()
}

func (mm *modelMapping) viewPickProvider() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render("Fetch Models from Provider") + "\n\n")

	for i, p := range mm.providers {
		enabled := successStyle.Render("✓")
		if !p.Enabled {
			enabled = errorStyle.Render("✗")
		}
		line := fmt.Sprintf("  %s %-20s %s", enabled, p.Name, mutedStyle.Render(p.Format))
		if i == mm.fetchProviderIdx {
			b.WriteString(selectedItemStyle.Render("▸ "+line[2:]) + "\n")
		} else {
			b.WriteString(normalItemStyle.Render(line) + "\n")
		}
	}

	if mm.fetchErr != "" {
		b.WriteString("\n" + errorStyle.Render("Error: "+mm.fetchErr))
	}

	b.WriteString("\n" + mutedStyle.Render("↑↓/jk: navigate │ Enter: fetch │ Esc: back"))
	return b.String()
}

func (mm *modelMapping) viewPickModel() string {
	var b strings.Builder

	if mm.fetchedProvider != nil {
		b.WriteString(headerStyle.Render(fmt.Sprintf("Models from %s", mm.fetchedProvider.Name)) + "\n\n")
	}

	if mm.fetchLoading {
		b.WriteString(mutedStyle.Render("  Fetching models..."))
		return b.String()
	}

	if len(mm.fetchedModels) == 0 {
		b.WriteString(mutedStyle.Render("  No models returned from API."))
		b.WriteString("\n\n" + mutedStyle.Render("Esc: back"))
		return b.String()
	}

	// Search bar.
	if mm.searching {
		b.WriteString(mutedStyle.Render("/") + mm.searchInput.View() + "\n\n")
	} else if mm.searchQuery != "" {
		b.WriteString(mutedStyle.Render(fmt.Sprintf("/%s", mm.searchQuery)) + "\n\n")
	}

	filtered := mm.filteredIndices()

	if len(filtered) == 0 {
		b.WriteString(mutedStyle.Render("  No models match search."))
		b.WriteString("\n\n" + mutedStyle.Render("Esc: back │ /: search"))
		return b.String()
	}

	for displayIdx, modelIdx := range filtered {
		m := mm.fetchedModels[modelIdx]
		checkbox := "[ ]"
		if mm.selectedModels[modelIdx] {
			checkbox = successStyle.Render("[✓]")
		}

		name := m.ID
		if m.Name != "" && m.Name != m.ID {
			name = fmt.Sprintf("%s %s", m.ID, mutedStyle.Render("("+m.Name+")"))
		}
		line := fmt.Sprintf("  %s %s", checkbox, name)
		if displayIdx == mm.modelCursor {
			b.WriteString(selectedItemStyle.Render("▸"+line[1:]) + "\n")
		} else {
			b.WriteString(normalItemStyle.Render(line) + "\n")
		}
	}

	selectedCount := 0
	for _, s := range mm.selectedModels {
		if s {
			selectedCount++
		}
	}

	b.WriteString("\n" + mutedStyle.Render(fmt.Sprintf("Showing %d/%d models", len(filtered), len(mm.fetchedModels))))
	if selectedCount > 0 {
		b.WriteString(mutedStyle.Render(fmt.Sprintf(" │ Selected: %d", selectedCount)))
	}
	b.WriteString("\n" + mutedStyle.Render("Space: toggle │ /: search │ Enter: confirm │ Esc: back"))
	return b.String()
}

func (mm *modelMapping) getMappings() []model.ModelMapping {
	return mm.mappings
}
