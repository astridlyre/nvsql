package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// searchPrompt asks what to look for. The cursor is a cell in it.
func searchPrompt(state app.State, room int) (text string, cursor int) {
	surface := style(state.Theme, theme.Surface)
	sign, news := "/", ""
	if state.Search.Up {
		sign = "?"
	}
	if state.Search.Missing {
		news = over(state.Theme, theme.Notice, theme.Surface).Render("not found")
	}
	reserved := lipgloss.Width(between+news) + 1
	if news == "" || room-reserved < nameRoom {
		news, reserved = "", 1
	}
	line, cursor := editedLine(state.Search.Input, max(room-reserved-1, 0))
	text = surface.Render(sign + line + " ")
	rest := news
	if rest == "" {
		rest = joinFitting(state, statusItems(state), room-lipgloss.Width(text)-len(between))
	}
	if rest == "" {
		return text, cursor + 1
	}
	return text + surface.Render(between) + rest, cursor + 1
}

// editedLine shows what is around the cursor of a line, which is at a cell of it
// or at the one after its end.
func editedLine(line app.Line, space int) (text string, cursor int) {
	before, after := grid.Clean(line.Text[:line.Cursor]), grid.Clean(line.Text[line.Cursor:])
	before = lastCells(before, space-min(lipgloss.Width(after), space/2))
	after = ansi.Truncate(after, space+1-lipgloss.Width(before), "")
	return before + after, lipgloss.Width(before)
}

// marked draws a text with what was searched for standing out.
func marked(text, pattern string, s, hit lipgloss.Style) string {
	var b strings.Builder
	for pattern != "" {
		start, end := grid.Find(text, pattern)
		if start < 0 {
			break
		}
		if start > 0 {
			b.WriteString(s.Render(text[:start]))
		}
		b.WriteString(hit.Render(text[start:end]))
		text = text[end:]
	}
	if text != "" || b.Len() == 0 {
		b.WriteString(s.Render(text))
	}
	return b.String()
}
