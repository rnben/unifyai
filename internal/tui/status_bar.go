package tui

import (
	"fmt"

	"unifyai/internal/model"
)

// StatusBar renders the bottom status bar.
func renderStatusBar(cfg *model.Config, serverRunning bool) string {
	port := cfg.ProxyPort
	providers := len(cfg.Providers)
	mappings := len(cfg.ModelMappings)

	status := statusOfflineStyle.Render("● STOPPED")
	if serverRunning {
		status = statusOnlineStyle.Render("● RUNNING")
	}

	info := fmt.Sprintf(" Port: %d | Providers: %d | Models: %d", port, providers, mappings)
	return footerStyle.Render(status + mutedStyle.Render(info))
}

// renderHelp renders the keybinding help bar.
func renderHelp(keys []keyBinding) string {
	out := ""
	for _, k := range keys {
		if out != "" {
			out += mutedStyle.Render(" │ ")
		}
		out += keyStyle.Render(k.key) + " " + mutedStyle.Render(k.desc)
	}
	return mutedStyle.Render(out)
}

type keyBinding struct {
	key  string
	desc string
}
