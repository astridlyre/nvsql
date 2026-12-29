// Package ui renders application state to text. It is pure: the same state
// always gives the same screen.
package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/theme"
)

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
		content := frame(state.Theme, title(state, r.Pane), paneContent(state, r), r.Width, r.Height, focused)
		layers = append(layers, lipgloss.NewLayer(content).X(r.X).Y(r.Y))
	}
	return lipgloss.NewCompositor(layers...).Render()
}

func paneContent(state app.State, r app.Region) string {
	inside := r.Inside()
	switch r.Pane {
	case app.Sidebar:
		return drawSidebar(state, inside.Width, inside.Height)
	case app.Results:
		return drawResults(state, inside.Width, inside.Height)
	case app.Query:
	}
	if state.Editor.Status == app.EditorStopped {
		return ansi.Wrap("Neovim stopped: "+state.Editor.Problem, inside.Width, "")
	}
	return drawScreen(state.Editor.Screen, state.Editor.Palette)
}

func title(state app.State, pane app.Pane) string {
	text := string(pane)
	if state.Zoomed && pane == state.Focus {
		text += " (zoomed)"
	}
	if summary := resultsSummary(state.Run); pane == app.Results && summary != "" {
		text += " · " + summary
	}
	return text
}

// statusBar shows the focused pane, the connection and a notice or the keys on
// the left, and any unfinished key sequence on the right.
func statusBar(state app.State) string {
	name := style(state.Theme, theme.Accent).Bold(true).Reverse(true).Render(" "+strings.ToUpper(string(state.Focus))+" ") + connectionLabel(state)
	pending := " " + state.PendingKeys

	room := state.Width - lipgloss.Width(name) - lipgloss.Width(pending)
	hints := keymap.Hints(keymap.Default, app.KeyContext(state))
	keys := style(state.Theme, theme.Muted).Render(joinFitting(hints, " • ", room-1))
	if state.Notice != "" {
		keys = style(state.Theme, theme.Notice).Render(ansi.Truncate(state.Notice, max(room-1, 0), "…"))
	}
	return fit(name+fit(" "+keys, room)+pending, state.Width)
}

// connectionLabel names the current connection. It is always in sight, because
// it says where a query would run.
func connectionLabel(state app.State) string {
	mark := connectionMarks[state.Connection.Status]
	if mark == "" {
		return ""
	}
	name := state.Profiles[state.Connection.Profile].Name
	return " " + mark + " " + ansi.Truncate(name, 24, "…") + " "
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
