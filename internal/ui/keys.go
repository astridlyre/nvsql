package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/theme"
)

// drawKeys lists all keys, in as many columns as it takes.
func drawKeys(state app.State, width, height int) string {
	const margin, gap = 2, 2
	title, key, help := style(state.Theme, theme.Muted), lipgloss.NewStyle().Bold(true), lipgloss.NewStyle()

	var columns [][]string
	column := []string{""}
	for _, section := range keymap.Guide(app.Bindings(state)) {
		if len(column) > 1 && len(column)+len(section.Entries)+2 > height {
			columns, column = append(columns, column), []string{""}
		}
		if len(column) > 1 {
			column = append(column, "")
		}
		column = append(column, title.Render(section.Title))
		wide := 0
		for _, entry := range section.Entries {
			wide = max(wide, lipgloss.Width(entry.Keys))
		}
		for _, entry := range section.Entries {
			column = append(column, key.Render(fit(entry.Keys, wide+margin))+help.Render(entry.Help))
		}
	}
	columns = append(columns, column)

	lines := make([]string, height)
	for i, column := range columns {
		wide, space := 0, gap
		if i == 0 {
			space = margin
		}
		for _, line := range column {
			wide = max(wide, lipgloss.Width(line))
		}
		for i := range lines {
			line := ""
			if i < len(column) {
				line = column[i]
			}
			lines[i] += strings.Repeat(" ", space) + fit(line, wide)
		}
	}
	for i := range lines {
		lines[i] = fit(lines[i], width)
	}
	return strings.Join(lines, "\n")
}
