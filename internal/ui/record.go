package ui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// drawRecord shows a whole row: names on the left, values on the right.
func drawRecord(record app.Record, run app.Run, look tableLook, pattern string, width, height int, focused bool) string {
	var lines []string
	for y := record.Top; y < min(record.Top+height, len(record.Lines)); y++ {
		line := record.Lines[y]
		text, null := look.text, look.null
		if focused && y == record.Line {
			text, null = look.row, look.rowNull
		}
		name, s, find := "", text, pattern
		if line.First || y == record.Top { // also if the value began above
			name = grid.TextUpTo(db.Value{Kind: db.Text, Text: run.Result.Columns[line.Column]}, record.Names)
			s = look.header
			if focused && line.Column == run.Column {
				s, find = look.cursor, ""
			}
		}
		value := text
		switch {
		case line.More, run.Result.Rows[run.Row][line.Column].Kind == db.Null:
			value = null
		case run.Result.Columns[line.Column] == run.Notes:
			value = look.note
		}
		room := width - record.Names - grid.Gap - 2*grid.Pad
		name, content := cell(name, record.Names, false), cell(line.Text, min(lipgloss.Width(line.Text), room), false)
		cells := []string{marked(name, places(name, find), s, look.hit), marked(content, places(content, pattern), value, look.hit)}
		lines = append(lines, joinCells(cells, text, width))
	}
	return strings.Join(lines, "\n")
}
