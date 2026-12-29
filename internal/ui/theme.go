package ui

import "charm.land/lipgloss/v2"

// Colours come from the terminal's own palette, so nvsql follows its theme.
var (
	accent = lipgloss.Color("6")

	focusStyle    = lipgloss.NewStyle().Bold(true).Reverse(true).Foreground(accent)
	hintStyle     = lipgloss.NewStyle().Faint(true)
	headerStyle   = lipgloss.NewStyle().Bold(true)
	noticeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	selectedStyle = lipgloss.NewStyle().Reverse(true)
)

// frameLook is how a pane's border looks.
type frameLook struct {
	border lipgloss.Border
	style  lipgloss.Style
}

var frameLooks = map[bool]frameLook{
	false: {border: lipgloss.NormalBorder(), style: lipgloss.NewStyle().Faint(true)},
	true:  {border: lipgloss.ThickBorder(), style: lipgloss.NewStyle().Foreground(accent)},
}
