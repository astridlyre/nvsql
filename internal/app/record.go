package app

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
)

// Record is one whole row of what the results pane shows, on as many lines as it
// takes. It is a view: the row and the column are those of the result, so that
// copying works the same and closing it leads back to the same value.
type Record struct {
	Open   bool
	Detail bool // it is a row of the detail, not of the last result
	Run    int  // the ID of that

	Row, Width int // what Lines were made for
	Names      int // the room for the names, in cells
	Lines      []RecordLine
	Line, Top  int // the cursor, and the first line in sight
}

// RecordLine is a line of one value.
type RecordLine struct {
	Column  int
	First   bool // of the value
	Wrapped bool // it goes on from the line before
	More    bool // not from the value: there is more of it than we show
	Text    string
}

const (
	// longestValue is how much of a value a row shows, in bytes, and longestRow
	// that of all together. Of those that no longer fit we show a little.
	longestValue = 256 << 10
	longestRow   = 1 << 20
	aLittle      = 1 << 10
)

func moreOfIt(state State) string {
	return "… There is more. " + keymap.First(Bindings(state), keymap.CopyValue) + " copies all of it."
}

// InRecord says whether the results pane shows a whole row.
func InRecord(state State) bool {
	return state.Record.Open && state.Record.Detail == state.Detail.Open && belongs(state.Record, Shown(state))
}

func belongs(record Record, run Run) bool {
	return record.Run == run.ID && run.Status == Succeeded && len(run.Result.Rows) > 0
}

func openRecord(state State) State {
	run := Shown(state)
	if run.Status != Succeeded || len(run.Result.Rows) == 0 {
		state.Notice = "There is no row here to show."
		return state
	}
	state.Record = Record{Open: true, Detail: state.Detail.Open, Run: run.ID}
	return state // fitRecord fills it
}

func moveInRecord(state State, move func(at, count int) int) State {
	r := &state.Record // our own copy
	if len(r.Lines) == 0 {
		return state
	}
	r.Line = move(r.Line, len(r.Lines))
	shown(&state).Column = r.Lines[r.Line].Column
	return state
}

// rowMoves says where each action leads.
var rowMoves = map[keymap.Action]int{keymap.NextRow: 1, keymap.PreviousRow: -1}

func moveRow(state State, action keymap.Action) State {
	run := shown(&state) // our own copy
	run.Row = clamp(run.Row+rowMoves[action], len(run.Result.Rows)-1)
	return state
}

// fitRecord lays out the row if it is another one or has another width, and
// scrolls so that the cursor is in sight. A row whose result is gone is closed,
// but not one that is only covered by a detail.
func fitRecord(state State) State {
	if !state.Record.Open {
		return state
	}
	run := state.Run
	if state.Record.Detail {
		run = state.Detail.Run
	}
	if !belongs(state.Record, run) || state.Record.Detail && !state.Detail.Open {
		state.Record = Record{}
		return state
	}
	inside, visible := insideOf(state, Results)
	if !visible || !InRecord(state) {
		return state
	}
	r := &state.Record // our own copy
	if r.Lines == nil || r.Row != run.Row || r.Width != inside.Width {
		r.Row, r.Width, r.Top = run.Row, inside.Width, 0
		r.Names = nameWidth(run.Result.Columns, inside.Width)
		r.Lines = recordLines(run, inside.Width-r.Names-grid.Gap-2*grid.Pad, moreOfIt(state))
		for i, line := range r.Lines {
			if line.Column == run.Column && line.First {
				r.Line = i
			}
		}
	}
	r.Top = grid.ScrollRows(r.Top, r.Line, inside.Height, len(r.Lines))
	return state
}

// nameWidth is the room for the names: at most a third.
func nameWidth(names []string, width int) int {
	widest := 1
	for _, name := range names {
		widest = max(widest, ansi.StringWidth(grid.Text(db.Value{Kind: db.Text, Text: name})))
	}
	return min(widest, max(width/3, 1))
}

func recordLines(run Run, width int, more string) []RecordLine {
	var lines []RecordLine
	room := longestRow
	for column, value := range run.Result.Rows[run.Row] {
		text, cut := grid.Laid(value, max(min(longestValue, room), aLittle))
		if value.Kind == db.Null && run.HideNull {
			text = ""
		}
		room -= len(text)
		for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
			for j, piece := range grid.Lines(line, width) {
				lines = append(lines, RecordLine{Column: column, First: i+j == 0, Wrapped: j > 0, Text: piece})
			}
		}
		if cut {
			lines = append(lines, RecordLine{Column: column, More: true, Text: more})
		}
	}
	return lines
}
