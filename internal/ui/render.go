// Package ui renders application state to text. It is pure: the same state
// always gives the same screen.
package ui

import (
	"charm.land/lipgloss/v2"
	"strings"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// Render draws the whole screen. Until the terminal size is known it draws
// nothing, which avoids a flash of badly placed text.
func Render(state app.State) string {
	if state.Width < 1 || state.Height < 1 {
		return ""
	}
	body := state.Height - app.StatusHeight
	layers := []*lipgloss.Layer{lipgloss.NewLayer(statusBar(state)).Y(body)}
	if state.Keys {
		if body > 0 {
			layers = append(layers, lipgloss.NewLayer(paint(state.Theme, theme.Overlay, drawKeys(state, state.Width, body))))
		}
		return lipgloss.NewCompositor(layers...).Render()
	}
	regions := app.Layout(state)
	for _, r := range regions {
		layers = append(layers, lipgloss.NewLayer(drawPane(state, r, joint(r, regions))).X(r.X).Y(r.Y))
	}
	return lipgloss.NewCompositor(layers...).Render()
}

// joint returns the row where the line above the results meets the edge of the
// sidebar, or -1.
func joint(region app.Region, regions []app.Region) int {
	for _, r := range regions {
		if region.Pane == app.Sidebar && r.Pane == app.Results {
			return r.Y - region.Y
		}
	}
	return -1
}

func paneContent(state app.State, inside app.Region) string {
	switch inside.Pane {
	case app.Sidebar:
		return drawSidebar(state, inside.Width, inside.Height)
	case app.Results:
		return drawResults(state, inside.Width, inside.Height)
	case app.Query:
	}
	if state.Editor.Status == app.EditorStopped {
		return strings.Join(grid.Lines("Neovim stopped: "+state.Editor.Problem, inside.Width), "\n")
	}
	return drawScreen(state.Editor.Screen, state.Editor.Palette)
}
