package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// runMessages stand in for the rows when there are none to show.
var runMessages = map[app.RunStatus]string{
	app.NotRun:     "No results yet",
	app.Running:    "Running, ctrl+c cancels",
	app.Cancelling: "Cancelling",
	app.Cancelled:  "Cancelled",
}

// drawResults shows what became of the last query.
func drawResults(state app.State, width, height int) string {
	run := app.Shown(state)
	message := runMessages[run.Status]
	switch {
	case state.Detail.Open && run.Status == app.Running:
		message = "Loading"
	case run.Text != "":
		return drawText(run, tableStyles(state.Theme), width, height, state.Focus == app.Results)
	case state.Detail.Open && run.Status == app.Succeeded && len(run.Result.Rows) == 0:
		message = "None"
	case run.Status == app.Failed:
		return padLines(style(state.Theme, theme.Error), cleanLines(run.Problem), width)
	case run.Status == app.Succeeded && len(run.Result.Columns) > 0:
		return drawTable(run, tableStyles(state.Theme), width, height, state.Focus == app.Results)
	case run.Status == app.Succeeded && run.Result.Affected == db.Unknown:
		message = "Done"
	case run.Status == app.Succeeded:
		message = count(int(run.Result.Affected), "row") + " affected"
	}
	return padLines(lipgloss.NewStyle(), message, width)
}

func drawText(run app.Run, look tableLook, width, height int, focused bool) string {
	text := app.TextLines(run, width)
	var lines []string
	for y := run.Top; y < min(run.Top+height, len(text)); y++ {
		s := look.text
		if focused && y == run.Row {
			s = look.cursor
		}
		lines = append(lines, s.Render(fit(strings.Repeat(" ", grid.Pad)+text[y], width)))
	}
	return strings.Join(lines, "\n")
}

func cleanLines(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = grid.Clean(lines[i])
	}
	return strings.Join(lines, "\n")
}

// padLines wraps text and lines it up with the cells of a table. The style
// covers the full width.
func padLines(s lipgloss.Style, text string, width int) string {
	lines := strings.Split(ansi.Wrap(text, max(width-2*grid.Pad, 1), ""), "\n")
	for i := range lines {
		lines[i] = s.Render(fit(strings.Repeat(" ", grid.Pad)+lines[i], width))
	}
	return strings.Join(lines, "\n")
}

// tableLook holds the styles of a table, so that they are made only once.
type tableLook struct {
	header, text, null, cursor lipgloss.Style
	row, rowNull               lipgloss.Style // in the row of the cursor
}

func tableStyles(t theme.Theme) tableLook {
	return tableLook{
		header: style(t, theme.Header), text: lipgloss.NewStyle(), null: style(t, theme.Muted), cursor: style(t, theme.Selection),
		row: style(t, theme.Surface), rowNull: over(t, theme.Muted, theme.Surface),
	}
}

func drawTable(run app.Run, look tableLook, width, height int, focused bool) string {
	last := lastColumn(run, width)
	header := make([]string, 0, last-run.Left)
	for i := run.Left; i < last; i++ {
		name := grid.Text(db.Value{Kind: db.Text, Text: run.Result.Columns[i]})
		header = append(header, look.header.Render(cell(name, run.Widths[i], isNumeric(run.Result.Rows, i))))
	}
	lines := []string{joinCells(header, look.text, width)}
	for y := run.Top; y < min(run.Top+height-app.HeaderHeight, len(run.Result.Rows)); y++ {
		text, null := look.text, look.null
		if focused && y == run.Row {
			text, null = look.row, look.rowNull
		}
		cells := make([]string, 0, last-run.Left)
		for x := run.Left; x < last; x++ {
			value, s := run.Result.Rows[y][x], text
			switch {
			case focused && y == run.Row && x == run.Column:
				s = look.cursor
			case value.Kind == db.Null:
				s = null
			}
			cells = append(cells, s.Render(cell(grid.Text(value), run.Widths[x], value.Kind == db.Number)))
		}
		lines = append(lines, joinCells(cells, text, width))
	}
	return strings.Join(lines, "\n")
}

// isNumeric looks at the first value a column has.
func isNumeric(rows [][]db.Value, column int) bool {
	for _, row := range rows {
		if row[column].Kind != db.Null {
			return row[column].Kind == db.Number
		}
	}
	return false
}

// lastColumn returns the end of the columns that are at least partly in sight.
func lastColumn(run app.Run, width int) int {
	used, last := 0, run.Left
	for last < len(run.Widths) && used < width {
		used += run.Widths[last] + grid.Gap
		last++
	}
	return last
}

// joinCells makes a row that fills the width.
func joinCells(cells []string, s lipgloss.Style, width int) string {
	gap := s.Render(strings.Repeat(" ", grid.Gap-2*grid.Pad))
	row := ansi.Truncate(strings.Join(cells, gap), width, "")
	return row + s.Render(strings.Repeat(" ", max(width-lipgloss.Width(row), 0)))
}

// cell pads a text to the width of its column, with some space on either side.
func cell(text string, width int, right bool) string {
	padding := strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
	side := strings.Repeat(" ", grid.Pad)
	if right {
		return side + padding + text + side
	}
	return side + text + padding + side
}

// resultsSummary says how the last query went. It names the connection only if
// that is no longer the current one.
func resultsSummary(state app.State) string {
	run := state.Run
	var parts []string
	if state.Detail.Open {
		parts = append(parts, grid.Clean(state.Detail.Title))
		if state.Detail.Run.Status == app.Failed {
			parts = append(parts, "failed")
		}
		return strings.Join(parts, "  ")
	}
	switch {
	case run.Status == app.Failed:
		parts = append(parts, "failed")
	case run.Status == app.Succeeded && len(run.Result.Columns) > 0:
		rows := count(len(run.Result.Rows), "row")
		if run.Result.Truncated {
			rows = "first " + rows
		}
		parts = append(parts, rows)
	}
	if run.Status == app.Succeeded || run.Status == app.Failed {
		parts = append(parts, duration(run.Took))
	}
	current := ""
	if len(state.Profiles) > 0 && state.Connection.Status != app.Disconnected {
		current = state.Profiles[state.Connection.Profile].Name
	}
	if run.Profile != "" && run.Profile != current {
		parts = append(parts, "on "+grid.Clean(run.Profile))
	}
	return strings.Join(parts, "  ")
}

// count writes 1 row, 2 rows, 1,000 rows.
func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return digits(n) + " " + noun
}

// digits writes 1,000.
func digits(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// duration writes a time with the precision people care about.
func duration(d time.Duration) string {
	switch {
	case d < 10*time.Millisecond:
		return fmt.Sprintf("%.1f ms", d.Seconds()*1000)
	case d < time.Second:
		return fmt.Sprintf("%.0f ms", d.Seconds()*1000)
	case d < time.Minute:
		return fmt.Sprintf("%.2f s", d.Seconds())
	}
	return d.Round(time.Second).String()
}
