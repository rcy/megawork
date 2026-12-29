package tui

import "github.com/charmbracelet/lipgloss"

var (
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	sectionStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	focusedLabelStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	labelStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	focusedInputStyle = lipgloss.NewStyle().Bold(true).Underline(true)
	valueStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	faintStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	helpStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	errStyle          = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
	clockStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212")).MarginLeft(2)
	progressStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).MarginLeft(2)
)
