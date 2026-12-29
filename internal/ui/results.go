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
	run := state.Run
	message := runMessages[run.Status]
	switch {
	case run.Status == app.Failed:
		return styleLines(style(state.Theme, theme.Error), ansi.Wrap(cleanLines(run.Problem), width, ""))
	case run.Status == app.Succeeded && len(run.Result.Columns) > 0:
		return drawTable(run, tableStyles(state.Theme), width, height, state.Focus == app.Results)
	case run.Status == app.Succeeded && run.Result.Affected == db.Unknown:
		message = "Done"
	case run.Status == app.Succeeded:
		message = count(int(run.Result.Affected), "row") + " affected"
	}
	return ansi.Wrap(message, width, "")
}

func cleanLines(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = grid.Clean(lines[i])
	}
	return strings.Join(lines, "\n")
}

func styleLines(s lipgloss.Style, text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = s.Render(lines[i])
	}
	return strings.Join(lines, "\n")
}

// tableLook holds the styles of a table, so that they are made only once.
type tableLook struct {
	header, null, cursor lipgloss.Style
	rule                 string // between columns, grid.Gap wide
}

func tableStyles(t theme.Theme) tableLook {
	muted := style(t, theme.Muted)
	return tableLook{header: style(t, theme.Header), null: muted, cursor: style(t, theme.Selection), rule: muted.Render(" │ ")}
}

func drawTable(run app.Run, look tableLook, width, height int, focused bool) string {
	last := lastColumn(run, width)
	header := make([]string, 0, last-run.Left)
	for i := run.Left; i < last; i++ {
		name := grid.Text(db.Value{Kind: db.Text, Text: run.Result.Columns[i]})
		header = append(header, look.header.Render(fit(name, run.Widths[i])))
	}
	lines := []string{joinCells(header, look.rule, width)}
	for y := run.Top; y < min(run.Top+height-app.HeaderHeight, len(run.Result.Rows)); y++ {
		cells := make([]string, 0, last-run.Left)
		for x := run.Left; x < last; x++ {
			cells = append(cells, drawCell(look, run.Result.Rows[y][x], run.Widths[x], focused && y == run.Row && x == run.Column))
		}
		lines = append(lines, joinCells(cells, look.rule, width))
	}
	return strings.Join(lines, "\n")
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

func joinCells(cells []string, rule string, width int) string {
	return ansi.Truncate(strings.Join(cells, rule), width, "")
}

func drawCell(look tableLook, value db.Value, width int, marked bool) string {
	text := grid.Text(value)
	padding := strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
	if value.Kind == db.Number {
		text = padding + text
	} else {
		text += padding
	}
	switch {
	case marked:
		return look.cursor.Render(text)
	case value.Kind == db.Null:
		return look.null.Render(text)
	}
	return text
}

// resultsSummary is a short description for the pane's title.
func resultsSummary(run app.Run) string {
	var parts []string
	if run.Status == app.Succeeded && len(run.Result.Columns) > 0 {
		rows := count(len(run.Result.Rows), "row")
		if run.Result.Truncated {
			rows = "first " + rows
		}
		parts = append(parts, rows)
	}
	if run.Status == app.Succeeded || run.Status == app.Failed {
		parts = append(parts, duration(run.Took))
	}
	if run.Profile != "" {
		parts = append(parts, grid.Clean(run.Profile))
	}
	return strings.Join(parts, " · ")
}

// count writes 1 row, 2 rows, 1,000 rows.
func count(n int, noun string) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	if n != 1 {
		noun += "s"
	}
	return digits + " " + noun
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
