package tui

import "github.com/charmbracelet/lipgloss"

var (
	subtle    = lipgloss.AdaptiveColor{Light: "#D9DCCF", Dark: "#383838"}
	highlight = lipgloss.AdaptiveColor{Light: "#874BFD", Dark: "#7D56F4"}
	special   = lipgloss.AdaptiveColor{Light: "#43BF6D", Dark: "#73F59F"}
	danger    = lipgloss.AdaptiveColor{Light: "#CC3333", Dark: "#FF6666"}
	muted     = lipgloss.AdaptiveColor{Light: "#888888", Dark: "#626262"}

	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(highlight).
			MarginBottom(1)

	appItemStyle = lipgloss.NewStyle().
			PaddingLeft(2)

	selectedItemStyle = lipgloss.NewStyle().
				PaddingLeft(1).
				BorderLeft(true).
				BorderStyle(lipgloss.ThickBorder()).
				BorderForeground(highlight).
				Foreground(highlight).
				Bold(true)

	dimItemStyle = lipgloss.NewStyle().
			PaddingLeft(2).
			Foreground(muted)

	helpStyle = lipgloss.NewStyle().
			Foreground(muted).
			MarginTop(1)

	statusStyle = lipgloss.NewStyle().
			Foreground(special)

	errorStyle = lipgloss.NewStyle().
			Foreground(danger)

	confirmStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(danger).
			MarginTop(1)

	appDetailStyle = lipgloss.NewStyle().
			Foreground(muted)

	dividerStyle = lipgloss.NewStyle().
			Foreground(subtle)
)
