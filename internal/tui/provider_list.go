package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"unifyai/internal/model"
)

// ProviderListMsg is sent when providers change.
type ProviderListMsg struct{}

// providerList handles the provider list screen.
type providerList struct {
	providers []model.Provider
	cursor    int
}

func newProviderList(providers []model.Provider) *providerList {
	return &providerList{
		providers: providers,
	}
}

func (pl *providerList) Init() tea.Cmd { return nil }

func (pl *providerList) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if pl.cursor > 0 {
				pl.cursor--
			}
		case "down", "j":
			if pl.cursor < len(pl.providers)-1 {
				pl.cursor++
			}
		}
	}
	return pl, nil
}

func (pl *providerList) View() string {
	if len(pl.providers) == 0 {
		return mutedStyle.Render("No providers configured. Press 'a' to add one.")
	}

	out := ""
	for i, p := range pl.providers {
		enabled := successStyle.Render("✓")
		if !p.Enabled {
			enabled = errorStyle.Render("✗")
		}

		line := fmt.Sprintf("  %s %-20s %-30s [%s]", enabled, p.Name, p.BaseURL, p.Format)
		if i == pl.cursor {
			out += selectedItemStyle.Render("▸ "+line[2:]) + "\n"
		} else {
			out += normalItemStyle.Render(line) + "\n"
		}
	}
	return out
}

func (pl *providerList) selectedProvider() *model.Provider {
	if len(pl.providers) == 0 || pl.cursor >= len(pl.providers) {
		return nil
	}
	return &pl.providers[pl.cursor]
}

func (pl *providerList) setProviders(providers []model.Provider) {
	pl.providers = providers
	if pl.cursor >= len(providers) {
		pl.cursor = len(providers) - 1
	}
	if pl.cursor < 0 {
		pl.cursor = 0
	}
}
