package tui

import "github.com/charmbracelet/lipgloss"

// Colors
var (
	colorPrimary   = lipgloss.Color("#7C3AED")
	colorSecondary = lipgloss.Color("#3B82F6")
	colorSuccess   = lipgloss.Color("#10B981")
	colorDanger    = lipgloss.Color("#EF4444")
	colorWarning   = lipgloss.Color("#F59E0B")
	colorMuted     = lipgloss.Color("#6B7280")
	colorBright    = lipgloss.Color("#F3F4F6")
	colorBg        = lipgloss.Color("#1F2937")
)

// Common styles.
var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBright).
			Background(colorPrimary).
			Padding(0, 2)

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorSecondary).
			MarginBottom(1)

	selectedItemStyle = lipgloss.NewStyle().
				Foreground(colorPrimary).
				Bold(true)

	normalItemStyle = lipgloss.NewStyle().
			Foreground(colorBright)

	mutedStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	errorStyle = lipgloss.NewStyle().
			Foreground(colorDanger).
			Bold(true)

	successStyle = lipgloss.NewStyle().
			Foreground(colorSuccess).
			Bold(true)

	statusOnlineStyle = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Bold(true)

	statusOfflineStyle = lipgloss.NewStyle().
				Foreground(colorDanger).
				Bold(true)

	keyStyle = lipgloss.NewStyle().
			Foreground(colorWarning).
			Bold(true)

	valueStyle = lipgloss.NewStyle().
			Foreground(colorBright)

	inputStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorSecondary).
			Padding(0, 1)

	focusedInputStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	buttonStyle = lipgloss.NewStyle().
			Foreground(colorBright).
			Background(colorPrimary).
			Padding(0, 2).
			Bold(true)

	footerStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			BorderTop(true).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(colorMuted).
			PaddingTop(1)

	tableHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorSecondary).
				BorderBottom(true).
				BorderStyle(lipgloss.NormalBorder()).
				BorderForeground(colorMuted)

	logTimeStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	logSuccessStyle = lipgloss.NewStyle().
			Foreground(colorSuccess)

	logErrorStyle = lipgloss.NewStyle().
			Foreground(colorDanger)

	// Chat styles.
	userMsgStyle = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Bold(true)

	assistantMsgStyle = lipgloss.NewStyle().
				Foreground(colorSuccess).
				Bold(true)

	chatMsgTextStyle = lipgloss.NewStyle().
				Foreground(colorBright)

	chatModelStyle = lipgloss.NewStyle().
			Foreground(colorPrimary).
			Bold(true)

	chatThinkingStyle = lipgloss.NewStyle().
				Foreground(colorMuted).
				Italic(true)
)
