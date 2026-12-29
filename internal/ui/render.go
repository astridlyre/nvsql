// Package ui renders application state to text. It is pure: the same state
// always gives the same screen.
package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
)

// placeholders stand in for panes that have no content yet.
var placeholders = map[app.Pane]string{
	app.Sidebar: "No connections yet",
	app.Query:   "The editor will go here",
	app.Results: "No results yet",
}

// Render draws the whole screen. Until the terminal size is known it draws
// nothing, which avoids a flash of badly placed text.
func Render(state app.State) string {
	if state.Width < 1 || state.Height < 1 {
		return ""
	}
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(statusBar(state)).Y(state.Height - app.StatusHeight),
	}
	for _, r := range app.Layout(state) {
		focused := r.Pane == state.Focus
		content := frame(title(state, r.Pane), placeholders[r.Pane], r.Width, r.Height, focused)
		layers = append(layers, lipgloss.NewLayer(content).X(r.X).Y(r.Y))
	}
	return lipgloss.NewCompositor(layers...).Render()
}

func title(state app.State, pane app.Pane) string {
	if state.Zoomed && pane == state.Focus {
		return string(pane) + " (zoomed)"
	}
	return string(pane)
}

// statusBar shows the focused pane and its keys on the left, and any
// unfinished key sequence on the right.
func statusBar(state app.State) string {
	name := focusStyle.Render(" " + strings.ToUpper(string(state.Focus)) + " ")
	pending := " " + state.PendingKeys

	room := state.Width - lipgloss.Width(name) - lipgloss.Width(pending)
	hints := keymap.Hints(keymap.Default, app.KeyContext(state.Focus))
	keys := hintStyle.Render(joinFitting(hints, " • ", room-1))
	return fit(name+fit(" "+keys, room)+pending, state.Width)
}

// joinFitting joins as many leading items as fit in width cells.
func joinFitting(items []string, separator string, width int) string {
	joined := ""
	for i, item := range items {
		next := item
		if i > 0 {
			next = joined + separator + item
		}
		if lipgloss.Width(next) > width {
			break
		}
		joined = next
	}
	return joined
}
