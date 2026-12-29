package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// runMessages stand in for the rows when there are none to show.
var runMessages = map[app.RunStatus]string{
	app.NotRun:    "No results yet",
	app.Cancelled: "Cancelled",
}

// drawResults shows what became of the last query.
func drawResults(state app.State, width, height int) string {
	run := app.Shown(state)
	message := runMessages[run.Status]
	switch {
	case state.Detail.Open && run.Status == app.Running:
		text := "Loading"
		if state.Planning.Active && state.Planning.ID == run.ID {
			text = "Planning, ctrl+c cancels"
			if state.Planning.Measure {
				text = "Running, ctrl+c cancels"
			}
		}
		message = loading(state, app.LoadingDetail, text)
	case run.Status == app.Running:
		message = loading(state, app.LoadingRows, "Running, ctrl+c cancels")
	case run.Status == app.Cancelling: // the user wants to know at once
		message = strings.TrimPrefix(loader(state, app.LoadingRows, "")+" Cancelling", " ")
	case state.Detail.Open && run.Status == app.Succeeded && len(run.Result.Rows) == 0:
		message = "None"
		if len(state.Detail.Rows) > 0 {
			message = "Nothing fits"
		}
	case run.Status == app.Failed:
		return padLines(style(state.Theme, theme.Error), cleanLines(run.Problem), width)
	case app.InRecord(state):
		return drawRecord(state.Record, run, tableStyles(state.Theme), app.Marked(state, app.Results), width, height, state.Focus == app.Results)
	case run.Status == app.Succeeded && len(run.Result.Columns) > 0:
		return drawTable(run, tableStyles(state.Theme), marks(state), width, height, state.Focus == app.Results)
	case run.Status == app.Succeeded && run.Result.Affected == db.Unknown:
		message = "Done"
	case run.Status == app.Succeeded:
		message = grid.Count(int(run.Result.Affected), "row") + " affected"
	}
	return padLines(lipgloss.NewStyle(), message, width)
}

// loading says what is going on, but nothing if it will be over in a moment.
func loading(state app.State, load app.Load, text string) string {
	picture := loader(state, load, "")
	if picture == "" {
		return ""
	}
	return picture + " " + text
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
	header, text, null, note, cursor lipgloss.Style
	hit                              lipgloss.Style // what was searched for
	row, rowNull                     lipgloss.Style // in the row of the cursor
}

func tableStyles(t theme.Theme) tableLook {
	return tableLook{
		header: style(t, theme.Header), text: lipgloss.NewStyle(), null: style(t, theme.Muted), cursor: style(t, theme.Selection), note: style(t, theme.Notice), hit: style(t, theme.Search),
		row: style(t, theme.Surface), rowNull: over(t, theme.Muted, theme.Surface),
	}
}

func drawTable(run app.Run, look tableLook, find finder, width, height int, focused bool) string {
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
			value, s, plain := run.Result.Rows[y][x], text, false
			switch {
			case focused && y == run.Row && x == run.Column:
				s, plain = look.cursor, true // selected as a whole
			case value.Kind == db.Null:
				s = null
			case run.Result.Columns[x] == run.Notes:
				s = look.note
			}
			shown := grid.TextUpTo(value, cmp.Or(run.Widest, grid.MaxWidth))
			if value.Kind == db.Null && run.HideNull {
				shown = ""
			}
			shown = cell(shown, run.Widths[x], value.Kind == db.Number)
			var hits [][2]int
			if !plain {
				hits = find(x, shown)
			}
			cells = append(cells, marked(shown, hits, s, look.hit))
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
		if pattern, _ := app.Filtered(state); !pattern.Empty() {
			parts = append(parts, fmt.Sprintf("%s of %s with \"%s\"", grid.Digits(len(state.Detail.Run.Result.Rows)), grid.Digits(len(state.Detail.Rows)),
				grid.Clean(strings.TrimSpace(state.Detail.Filter.Input.Text))))
		}
		if state.Detail.Run.Status == app.Failed {
			parts = append(parts, "failed")
		}
		if state.Detail.Run.Took > 0 {
			parts = append(parts, grid.Duration(state.Detail.Run.Took))
		}
		return strings.Join(parts, "  ")
	}
	batch := state.Batch
	reached := slices.IndexFunc(batch.Runs, func(r app.Run) bool { return r.Status == app.NotRun })
	if reached < 0 {
		reached = len(batch.Runs)
	}
	switch {
	case run.Title != "":
		parts = append(parts, grid.Clean(run.Title))
	case batch.Shown && run.Status == app.Running:
		parts = append(parts, strings.TrimPrefix(loader(state, app.LoadingRows, "")+" ", " ")+"running "+position(batch.At, batch), "ctrl+c cancels")
	case batch.Shown && reached < len(batch.Runs):
		parts = append(parts, "stopped at "+position(reached-1, batch))
	case batch.Shown:
		parts = append(parts, grid.Count(len(batch.Runs), "statement"))
	case len(batch.Runs) > 0:
		parts = append(parts, position(batch.At, batch))
	}
	switch {
	case batch.Shown: // it tells for each
	case run.Status == app.Failed:
		parts = append(parts, "failed")
	case run.Status == app.Succeeded && len(run.Result.Columns) > 0:
		parts = append(parts, app.RowsOf(run))
	}
	took := run.Took
	if batch.Shown {
		took = 0
		for _, one := range batch.Runs {
			took += one.Took
		}
	}
	if run.Status == app.Succeeded || run.Status == app.Failed {
		parts = append(parts, grid.Duration(took))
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

// position says which of several statements it is.
func position(at int, batch app.Batch) string {
	return grid.Digits(at+1) + " of " + grid.Digits(len(batch.Runs))
}
