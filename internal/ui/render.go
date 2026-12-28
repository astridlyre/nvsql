// Package ui renders application state to text. It is pure: the same state
// always gives the same screen.
package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
)

var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	hintStyle  = lipgloss.NewStyle().Faint(true)
)

// Render draws the whole screen. Until the terminal size is known it draws
// nothing, which avoids a flash of badly placed text.
func Render(state app.State, bindings []keymap.Binding) string {
	if state.Width == 0 || state.Height == 0 {
		return ""
	}
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		titleStyle.Render("nvsql "+state.Version),
		"",
		state.Usage,
		"",
		hintStyle.Render(keyHints(bindings)),
	)
	return lipgloss.Place(state.Width, state.Height, lipgloss.Center, lipgloss.Center, content)
}

func keyHints(bindings []keymap.Binding) string {
	hints := make([]string, len(bindings))
	for i, binding := range bindings {
		hints[i] = strings.Join(binding.Keys, "/") + " " + binding.Help
	}
	return strings.Join(hints, " • ")
}
