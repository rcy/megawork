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
	workPhaseStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	breakPhaseStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	toggleOnStyle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("212")).Padding(0, 1)
	toggleOffStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Padding(0, 1)
)
