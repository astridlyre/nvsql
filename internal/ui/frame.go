package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/theme"
)

// drawPane draws a pane with the space and the lines around it, exactly as
// large as its region. A line starts at row joint of the pane's right edge, or
// nowhere if that is negative.
func drawPane(state app.State, region app.Region, joint int) string {
	inside := region.Inside()
	content := fitLines(paneContent(state, inside), inside.Width, inside.Height)
	left := strings.Repeat(" ", min(inside.X-region.X, region.Width))
	edge, corner := "", ""
	if region.Pane == app.Sidebar && region.Width < state.Width {
		edge, corner = divider(state.Theme, "│"), divider(state.Theme, "├")
	}

	rows := make([]string, region.Height)
	for y := range rows {
		text := ""
		if i := y - (inside.Y - region.Y); i >= 0 && i < len(content) {
			text = left + content[i]
		} else if y == 0 && region.Pane == app.Results {
			text = resultsHeading(state, region.Width)
		}
		end := edge
		if y == joint {
			end = corner
		}
		rows[y] = fit(text, region.Width-lipgloss.Width(end)) + end
	}
	return paint(state.Theme, tone(state, region.Pane), strings.Join(rows, "\n"))
}

// tone says what lies under a pane.
func tone(state app.State, pane app.Pane) theme.Role {
	switch {
	case app.Passing(state, pane):
		return theme.Overlay
	case pane == app.Query:
		return theme.Query
	}
	return theme.Panel
}

// heading is the title of a pane. It is bold in the pane that has the focus.
func heading(state app.State, pane app.Pane, text string) string {
	role := theme.Muted
	if state.Focus == pane {
		role = theme.Header
	}
	return style(state.Theme, role).Render(text)
}

// resultsHeading is a line that says how the last query went.
func resultsHeading(state app.State, width int) string {
	summary := resultsSummary(state)
	for _, going := range []struct {
		load app.Load
		text string
	}{{app.LoadingExport, "exporting"}, {app.LoadingOrigins, "looking for its table"}} {
		if picture := loader(state, going.load, ""); picture != "" {
			summary = strings.TrimPrefix(summary+"  "+picture+" "+going.text+", ctrl+c cancels", "  ")
		}
	}
	if summary == "" {
		summary = "results"
	}
	title := ansi.Truncate(" "+summary+" ", max(width-1, 0), "")
	return divider(state.Theme, "─") + heading(state, app.Results, title) +
		divider(state.Theme, strings.Repeat("─", max(width-1-lipgloss.Width(title), 0)))
}

// divider draws a piece of a line between panes. Where their backgrounds differ it
// takes no line, only the space.
func divider(t theme.Theme, line string) string {
	if t.Look(theme.Panel).Background != t.Look(theme.Query).Background {
		return strings.Repeat(" ", lipgloss.Width(line))
	}
	return style(t, theme.Line).Render(line)
}

// fitLines crops or pads text to exactly height lines of width cells.
func fitLines(text string, width, height int) []string {
	lines := strings.Split(text, "\n")
	fitted := make([]string, height)
	for i := range fitted {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		fitted[i] = fit(line, width)
	}
	return fitted
}

// fit crops or pads one line to exactly width cells. It measures cells rather
// than bytes, and leaves colour codes intact.
func fit(line string, width int) string {
	have := lipgloss.Width(line)
	if have > width {
		line = ansi.Truncate(line, max(width, 0), "")
		have = lipgloss.Width(line)
	}
	return line + strings.Repeat(" ", max(width-have, 0))
}
