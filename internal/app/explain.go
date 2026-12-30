package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// Planning is a plan on its way. It keeps the session of a connection busy,
// also once nobody wants to see the plan any more.
type Planning struct {
	ID         int
	Active     bool
	Connection int
	Measure    bool // the statement runs, to see how that goes
}

// widestStep is the room for the text of a step, in cells.
const widestStep = 300

// unexplainable says why a statement can't be explained, or measured, if so.
// Measuring runs it, so that is only for what surely changes nothing.
func unexplainable(statement string, measure bool, syntax sqltext.Syntax, keys []keymap.Binding) (problem string) {
	first := sqltext.FirstWord(statement, syntax)
	switch {
	case len(syntax.Explained) == 0:
		return "nvsql can't explain statements of this kind of database."
	case !slices.Contains(syntax.Explained, first):
		return grid.Clean(strings.ToUpper(first)) + " has no plan."
	case !measure:
	case len(syntax.Measured) == 0:
		return "nvsql can't measure in this database. " + keymap.First(keys, keymap.ExplainStatement) + " shows the plan."
	case !slices.Contains(syntax.Measured, first) || sqltext.Changes(statement, syntax):
		return "Not run: it may change something. " + keymap.First(keys, keymap.ExplainStatement) + " shows its plan."
	case !syntax.MeasuresSafely && sqltext.Unfamiliar(statement, syntax) != "":
		return "Not run: it calls " + grid.Clean(sqltext.Unfamiliar(statement, syntax)) + "(), which may change something. " +
			keymap.First(keys, keymap.ExplainStatement) + " shows its plan."
	}
	return ""
}

// requestPlan shows the plan of a statement, connecting again first if need be.
func requestPlan(state State, statement string, place Place, measure bool) (State, []Effect) {
	if problem := unexplainable(statement, measure, currentProfile(state).Syntax, Bindings(state)); problem != "" {
		state.Notice = problem
		return state, nil
	}
	if again, effects, ok := reopenFor(state, Next{Plan: statement, Place: place, Measure: measure}); ok {
		return again, effects
	}
	return explain(state, statement, place, measure)
}

// explain asks for the plan of a statement and makes room for it. The focus
// stays, as after running one.
func explain(state State, statement string, place Place, measure bool) (State, []Effect) {
	state.Asked = Question{ID: state.Asked.ID + 1, Answered: true} // nothing about a table
	id, connection := state.Asked.ID, state.Connection.ID
	state.Planning = Planning{ID: id, Active: true, Connection: connection, Measure: measure}
	title := "plan  estimates"
	if measure {
		title = "plan  measured"
	}
	state.Detail = Detail{Open: true, Title: title, From: Query, Run: Run{ID: id, Statement: statement, Place: place, Status: Running}}
	state.ResultsHidden = false
	return state, []Effect{Explain{ID: id, Connection: connection, Statement: statement, Measure: measure}}
}

// stopPlanning stops a plan that is on its way. The session is free only once
// the answer comes.
func stopPlanning(state State) (State, []Effect) {
	shown := state.Detail.Run.ID == state.Planning.ID
	if !state.Planning.Active || shown && state.Detail.Run.Status == Cancelling {
		return state, nil
	}
	if shown {
		state.Detail.Run.Status = Cancelling
	}
	return state, []Effect{CancelExplain{ID: state.Planning.ID}}
}

func explained(state State, event Explained) State {
	if !state.Planning.Active || state.Planning.ID != event.ID {
		return state
	}
	state.Planning.Active = false
	if run := &state.Detail.Run; run.ID == event.ID { // our own copy
		columns := planColumns
		if state.Planning.Measure {
			columns, run.Took = measuredColumns, event.Took
		}
		run.Status, run.Result = Succeeded, planTable(event.Steps, columns)
		run.Widest, run.HideNull, run.Notes = widestStep, true, noteColumn
		run.Widths = grid.WidthsUpTo(run.Result, widestStep)
	}
	return state
}

func explainFailed(state State, event ExplainFailed) (State, []Effect) {
	if !state.Planning.Active || state.Planning.ID != event.ID {
		return state, nil
	}
	state.Planning.Active = false
	if run := &state.Detail.Run; run.ID == event.ID { // our own copy
		run.Status, run.Problem = Failed, event.Problem
		if event.Cancelled {
			run.Status = Cancelled
		} else if !event.ConnectionLost {
			return state, markMistake(state, *run, event.Mistake)
		}
	}
	if event.ConnectionLost && state.Connection.awaits(state.Planning.Connection, Connected) {
		return loseConnection(state, event.Problem)
	}
	return state, nil
}

// planColumn is a column of a plan.
type planColumn struct {
	name  string
	value func(step db.Step, note string) db.Value
}

// The steps come last, because they need the most room.
var (
	planColumns = []planColumn{
		{"rows", func(s db.Step, _ string) db.Value { return s.Rows }},
		{"cost", func(s db.Step, _ string) db.Value { return s.Cost }},
		{noteColumn, noted},
		{"step", indented},
	}
	measuredColumns = []planColumn{
		{"expected", func(s db.Step, _ string) db.Value { return s.Rows }},
		{"rows", func(s db.Step, _ string) db.Value { return s.Measured.Rows }},
		{"loops", func(s db.Step, _ string) db.Value { return s.Measured.Loops }},
		{"ms", func(s db.Step, _ string) db.Value { return s.Measured.Millis }},
		{noteColumn, noted},
		{"step", indented},
	}
)

// noteColumn says why a step is worth a look.
const noteColumn = "note"

func noted(_ db.Step, note string) db.Value {
	if note == "" {
		return db.Value{}
	}
	return db.Value{Kind: db.Text, Text: note}
}

func indented(s db.Step, _ string) db.Value {
	return db.Value{Kind: db.Text, Text: strings.Repeat("  ", s.Depth) + s.Text}
}

// planTable lays out a plan as a table, without columns that the database says
// nothing about.
func planTable(steps []db.Step, columns []planColumn) db.Result {
	result := db.Result{Rows: make([][]db.Value, len(steps))}
	texts := notes(steps)
	for _, column := range columns {
		values, known := make([]db.Value, len(steps)), false
		for i, step := range steps {
			values[i] = column.value(step, texts[i])
			known = known || values[i].Kind != db.Null
		}
		if !known {
			continue
		}
		result.Columns = append(result.Columns, column.name)
		for i, value := range values {
			result.Rows[i] = append(result.Rows[i], value)
		}
	}
	return result
}
