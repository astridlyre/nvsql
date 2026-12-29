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
	line := style(state.Theme, theme.Line)
	edge, corner := "", ""
	if region.Pane == app.Sidebar && region.Width < state.Width {
		edge, corner = line.Render("│"), line.Render("├")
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
	return strings.Join(rows, "\n")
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
	if picture := loader(state, app.LoadingExport, ""); picture != "" {
		summary = strings.TrimPrefix(summary+"  "+picture+" exporting, ctrl+c cancels", "  ")
	}
	if summary == "" {
		summary = "results"
	}
	title := ansi.Truncate(" "+summary+" ", max(width-1, 0), "")
	line := style(state.Theme, theme.Line)
	return line.Render("─") + heading(state, app.Results, title) +
		line.Render(strings.Repeat("─", max(width-1-lipgloss.Width(title), 0)))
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
