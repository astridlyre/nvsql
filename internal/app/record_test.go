package app

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
)

func text(s string) db.Value { return db.Value{Kind: db.Text, Text: s} }

// letters is a result with short, long and missing values.
func letters() db.Result {
	return db.Result{Columns: []string{"id", "body", "note"}, Rows: [][]db.Value{
		{number("1"), text("one\ntwo\nthree"), {}},
		{number("2"), text(`{"a":1}`), text("x")},
		{number("3"), text(strings.Repeat("line\n", 50)), text("last")},
	}}
}

// inResults is connected, with a result and the focus on it.
func inResults(result db.Result) State {
	state, _ := play(connected(), append([]Event{request, QueryFinished{ID: 1, Result: result}}, keys("ctrl+w j")...))
	return state
}

func texts(state State) []string {
	var lines []string
	for _, line := range state.Record.Lines {
		lines = append(lines, line.Text)
	}
	return lines
}

func TestWholeRow(t *testing.T) {
	start := inResults(letters())
	open, _ := play(start, keys("enter"))
	if want := []RecordLine{
		{Column: 0, First: true, Text: "1"},
		{Column: 1, First: true, Text: "one"}, {Column: 1, Text: "two"}, {Column: 1, Text: "three"},
		{Column: 2, First: true, Text: "NULL"},
	}; !reflect.DeepEqual(open.Record.Lines, want) || KeyContext(open) != keymap.Record {
		t.Errorf("%s: %+v", KeyContext(open), open.Record.Lines)
	}
	for _, tt := range []struct {
		typed             string
		row, column, line int
		open              bool
	}{
		{"enter", 0, 0, 0, true},
		{"l enter", 0, 1, 1, true}, // at the value we were on
		{"enter j j", 0, 1, 2, true},
		{"enter j j j j j j", 0, 2, 4, true},
		{"enter G g g", 0, 0, 0, true},
		{"l enter j l", 1, 1, 1, true}, // the same column of the next row
		{"l enter l l l l h", 1, 1, 1, true},
		{"enter h", 0, 0, 0, true},
		{"enter l l j ctrl+d", 2, 1, 6, true},
		{"enter j j esc", 0, 1, 0, false},
		{"enter j j q", 0, 1, 0, false},
		{"enter q q j", 1, 0, 0, false}, // one too many does no harm
		{"enter j l l esc j l", 2, 2, 0, false},
		{"enter ctrl+w k ctrl+w j j", 0, 1, 1, true}, // still there when we come back
	} {
		state, _ := play(start, keys(tt.typed))
		if state.Run.Row != tt.row || state.Run.Column != tt.column || InRecord(state) != tt.open || tt.open && state.Record.Line != tt.line {
			t.Errorf("%q: row %d, column %d, line %d, open %v", tt.typed, state.Run.Row, state.Run.Column, state.Record.Line, InRecord(state))
		}
	}

	next, _ := play(start, keys("enter l"))
	if got := texts(next); !slices.Contains(got, `  "a": 1`) {
		t.Errorf("JSON: %q", got)
	}
	_, effects := play(start, keys("enter l l j j j y c"))
	if want := (Copy{What: "body", Text: strings.Repeat("line\n", 50)}); !slices.Contains(effects, Effect(want)) {
		t.Errorf("copied %+v", effects)
	}
}

func TestWholeRowNeedsARow(t *testing.T) {
	empty := letters()
	empty.Rows = nil
	for name, state := range map[string]State{"no rows": inResults(empty), "a change": inResults(db.Result{Affected: 1})} {
		state, _ = play(state, keys("enter"))
		if InRecord(state) || state.Notice == "" {
			t.Errorf("%s: open %v, notice %q", name, InRecord(state), state.Notice)
		}
	}
	if state, _ := play(connected(), keys("ctrl+w j enter j l esc")); InRecord(state) {
		t.Error("without a query")
	}
}

// A row is only shown as long as its result is.
func TestWholeRowGoesWithItsResult(t *testing.T) {
	start, _ := play(inResults(letters()), keys("l enter j"))
	plan := []Event{QueryRequested{Text: "select 1", For: ToExplain}, Explained{ID: 1, Steps: []db.Step{{Text: "Scan"}, {Text: "Other"}}}}
	start.Profiles[0].Syntax = planner().Profiles[0].Syntax

	state, _ := play(start, []Event{request, QueryFinished{ID: 2, Result: letters()}})
	if InRecord(state) {
		t.Error("open after another query")
	}
	state, _ = play(start, plan)
	if InRecord(state) {
		t.Error("the plan is behind it")
	}
	state, _ = play(state, keys("esc"))
	if !InRecord(state) || state.Record.Line != 2 {
		t.Errorf("after the plan: %+v", state.Record)
	}
	state, _ = play(start, append(plan, keys("j enter")...))
	if got := texts(state); !InRecord(state) || !slices.Contains(got, "Other") {
		t.Errorf("a step: %q", got)
	}
	for _, key := range []string{"esc", "q"} {
		back, _ := play(state, keys(key))
		if InRecord(back) || KeyContext(back) != keymap.Detail {
			t.Errorf("one %s goes one step back", key)
		}
		if back, _ = play(back, keys(key)); back.Detail.Open {
			t.Errorf("the second %s closes the plan", key)
		}
	}
}

func TestHugeValuesAreCutInARow(t *testing.T) {
	result := letters()
	for i := range 3 {
		result.Rows[0][i] = text(strings.Repeat("some words ", 1<<20))
	}
	state, _ := play(inResults(result), keys("enter"))
	size := 0
	for _, line := range state.Record.Lines {
		size += len(line.Text)
	}
	if size > 2<<20 || size < 100_000 {
		t.Errorf("%d bytes", size)
	}
	if last := state.Record.Lines[len(state.Record.Lines)-1]; !last.More || last.Column != 2 {
		t.Errorf("ends with %+v", last)
	}
}

func TestWholeRowFollowsTheWidth(t *testing.T) {
	result := letters()
	result.Rows[0][1] = text(strings.Repeat("some words ", 30))
	state, _ := play(inResults(result), keys("l enter j j"))
	before := len(state.Record.Lines)
	state, _ = play(state, []Event{Resized{Width: 200, Height: 30}})
	if after := len(state.Record.Lines); after >= before || state.Run.Column != 1 || state.Record.Lines[state.Record.Line].Column != 1 {
		t.Errorf("%d lines, before %d; %+v", after, before, state.Record)
	}
}

// The ID is all that tells one result from another with as many rows.
func TestWholeRowOfAnotherResult(t *testing.T) {
	state, _ := play(inResults(letters()), keys("enter"))
	state.Run.ID++
	if InRecord(state) || fitRecord(state).Record.Open {
		t.Error("still open")
	}
}

// Whatever happens, the cursor is on a line in sight, and on the value of the
// column that would be copied.
func TestWholeRowHoldsTogether(t *testing.T) {
	random := rand.New(rand.NewPCG(11, 12)) //nolint:gosec // only picks what to do
	typed := strings.Fields("enter enter enter j j k h l l g G ctrl+d ctrl+u esc ctrl+w o p y c 0 $ down right / / n N n x backspace")
	state := inResults(letters())
	state.Profiles[0].Syntax = planner().Profiles[0].Syntax
	opened := 0
	for range 30_000 {
		event := keys(typed[random.IntN(len(typed))])[0]
		switch random.IntN(40) {
		case 0:
			event = Resized{Width: random.IntN(120), Height: random.IntN(40)}
		case 1:
			event = QueryRequested{Text: "select 1", For: ToRun}
		case 2:
			result := letters()
			result.Rows = result.Rows[:random.IntN(4)]
			event = QueryFinished{ID: state.Run.ID, Result: result}
		case 3:
			event = QueryRequested{Text: "select 1", For: ToExplain}
		case 4:
			event = Explained{ID: state.Planning.ID, Steps: []db.Step{{Text: "Scan"}, {Text: "Other"}}}
		}
		state, _ = Update(state, event)
		if state.Focus != Results {
			state = focus(state, Results)
		}
		inside, visible := insideOf(state, Results)
		if !InRecord(state) || !visible || inside.Width < 1 || inside.Height < 1 {
			continue
		}
		opened++
		run, r := Shown(state), state.Record
		if run.Row >= len(run.Result.Rows) || r.Line >= len(r.Lines) || r.Lines[r.Line].Column != run.Column || r.Line < r.Top || r.Line >= r.Top+inside.Height {
			t.Fatalf("after %+v: row %d, column %d, %+v in %+v", event, run.Row, run.Column, r, inside)
		}
		for _, line := range r.Lines {
			if room := max(inside.Width-r.Names-grid.Gap-2*grid.Pad, 2); !line.More && ansi.StringWidth(line.Text) > room {
				t.Fatalf("after %+v: %q is wider than %d", event, line.Text, room)
			}
		}
		for column := range run.Result.Columns {
			first := slices.IndexFunc(r.Lines, func(l RecordLine) bool { return l.Column == column })
			value, _ := grid.Laid(run.Result.Rows[run.Row][column], 100)
			if first < 0 || !r.Lines[first].First || value != "" && !strings.HasPrefix(value, strings.TrimRight(r.Lines[first].Text, " ")) {
				t.Fatalf("after %+v: column %d isn't that of row %d: %+v", event, column, run.Row, r)
			}
		}
	}
	if opened < 2000 {
		t.Errorf("a row was open only %d times", opened)
	}
}
