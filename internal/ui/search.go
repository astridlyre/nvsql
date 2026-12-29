package ui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// searchPrompt asks what to look for. The cursor is a cell in it.
func searchPrompt(state app.State, room int) (text string, cursor int) {
	sign, news := "/", ""
	if state.Search.Up {
		sign = "?"
	}
	if state.Search.Missing {
		news = "not found"
	}
	return findPrompt(state, sign, state.Search.Input, news, room)
}

// filterPrompt asks what to show of a list.
func filterPrompt(state app.State, room int) (text string, cursor int) {
	news := ""
	if len(state.Detail.Run.Result.Rows) == 0 {
		news = "nothing fits"
	}
	return findPrompt(state, "filter ", state.Detail.Filter.Input, news, room)
}

// findPrompt shows what is typed after a sign, and then news or the keys.
func findPrompt(state app.State, sign string, input app.Line, news string, room int) (text string, cursor int) {
	surface := style(state.Theme, theme.Surface)
	if news != "" {
		news = over(state.Theme, theme.Notice, theme.Surface).Render(news)
	}
	reserved := lipgloss.Width(between+news) + len(sign)
	if news == "" || room-reserved < nameRoom {
		news, reserved = "", len(sign)
	}
	line, cursor := editedLine(input, max(room-reserved-1, 0))
	text = surface.Render(sign + line + " ")
	rest := news
	if rest == "" {
		rest = joinFitting(state, statusItems(state), room-lipgloss.Width(text)-len(between))
	}
	if rest == "" {
		return text, cursor + len(sign)
	}
	return text + surface.Render(between) + rest, cursor + len(sign)
}

// editedLine shows what is around the cursor of a line, which is at a cell of it
// or at the one after its end.
func editedLine(line app.Line, space int) (text string, cursor int) {
	before, after := grid.Clean(line.Text[:line.Cursor]), grid.Clean(line.Text[line.Cursor:])
	before = lastCells(before, space-min(lipgloss.Width(after), space/2))
	after = ansi.Truncate(after, space+1-lipgloss.Width(before), "")
	return before + after, lipgloss.Width(before)
}

// finder says which pieces of a text in some column to mark.
type finder func(column int, text string) [][2]int

// marks finds what was searched for or, if nothing was, what made a row fit the
// filter.
func marks(state app.State) finder {
	if pattern := app.Marked(state, app.Results); pattern != "" {
		return func(_ int, text string) [][2]int { return places(text, pattern) }
	}
	pattern, columns := app.Filtered(state)
	return func(column int, text string) [][2]int {
		if pattern.Empty() || !slices.Contains(columns, column) {
			return nil
		}
		return pattern.Spans(text)
	}
}

func places(text, pattern string) [][2]int {
	var found [][2]int
	for at := 0; pattern != ""; {
		start, end := grid.Find(text[at:], pattern)
		if start < 0 {
			break
		}
		found, at = append(found, [2]int{at + start, at + end}), at+end
	}
	return found
}

// marked draws a text with some places in it standing out.
func marked(text string, places [][2]int, s, hit lipgloss.Style) string {
	var b strings.Builder
	at := 0
	for _, place := range places {
		if place[0] > at {
			b.WriteString(s.Render(text[at:place[0]]))
		}
		b.WriteString(hit.Render(text[place[0]:place[1]]))
		at = place[1]
	}
	if at < len(text) || at == 0 {
		b.WriteString(s.Render(text[at:]))
	}
	return b.String()
}
