package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/viewport"

	"unifyai/internal/model"
)

// LogViewer displays request logs.
type LogViewer struct {
	vp   viewport.Model
	logs []model.LogEntry
}

func newLogViewer() *LogViewer {
	vp := viewport.New(80, 20)
	return &LogViewer{
		vp: vp,
	}
}

func (lv *LogViewer) Init() tea.Cmd { return nil }

func (lv *LogViewer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	lv.vp, cmd = lv.vp.Update(msg)
	return lv, cmd
}

func (lv *LogViewer) View() string {
	if len(lv.logs) == 0 {
		return mutedStyle.Render("No requests logged yet.")
	}
	return lv.vp.View()
}

func (lv *LogViewer) SetSize(width, height int) {
	lv.vp.Width = width
	lv.vp.Height = height - 4 // Leave room for header
}

func (lv *LogViewer) UpdateLogs(logs []model.LogEntry) {
	lv.logs = logs
	lv.vp.SetContent(lv.renderLogs())
}

func (lv *LogViewer) renderLogs() string {
	var b strings.Builder

	// Header.
	b.WriteString(tableHeaderStyle.Render(
		fmt.Sprintf("  %-19s %-20s %-10s %-6s %-10s",
			"Time", "Model", "Provider", "Code", "Duration"),
	) + "\n")

	// Show most recent first.
	start := len(lv.logs) - 1
	end := -1
	step := -1
	if start < 0 {
		return ""
	}

	for i := start; i != end; i += step {
		entry := lv.logs[i]
		codeStyle := logSuccessStyle
		if entry.StatusCode >= 400 {
			codeStyle = logErrorStyle
		}

		line := fmt.Sprintf("  %-19s %-20s %-10s %s %-10s",
			entry.Timestamp.Format("15:04:05.000"),
			entry.Model,
			entry.Provider,
			codeStyle.Render(fmt.Sprintf("%-6d", entry.StatusCode)),
			entry.Duration,
		)
		b.WriteString(line + "\n")
	}

	return b.String()
}
