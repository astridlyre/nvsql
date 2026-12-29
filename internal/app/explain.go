package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// Planning is a plan on its way. It keeps the session of a connection busy,
// also once nobody wants to see the plan any more.
type Planning struct {
	ID         int
	Active     bool
	Connection int
}

// widestStep is the room for the text of a step, in cells.
const widestStep = 300

// explainable says why there is no plan for a statement, if so.
func explainable(statement string, syntax sqltext.Syntax) (problem string) {
	first := sqltext.FirstWord(statement, syntax)
	switch {
	case len(syntax.Explained) == 0:
		return "nvsql can't explain statements of this kind of database."
	case !slices.Contains(syntax.Explained, first):
		return grid.Clean(strings.ToUpper(first)) + " has no plan."
	}
	return ""
}

// explain asks for the plan of a statement and makes room for it. The focus
// stays, as after running one.
func explain(state State, statement string) (State, []Effect) {
	state.Asked = Question{ID: state.Asked.ID + 1, Answered: true} // nothing about a table
	id, connection := state.Asked.ID, state.Connection.ID
	state.Planning = Planning{ID: id, Active: true, Connection: connection}
	state.Detail = Detail{Open: true, Title: "plan  estimates", From: Query, Run: Run{ID: id, Statement: statement, Status: Running}}
	state.ResultsHidden = false
	return state, []Effect{Explain{ID: id, Connection: connection, Statement: statement}}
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
		run.Status, run.Result, run.Widest = Succeeded, planTable(event.Steps), widestStep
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
		}
	}
	if event.ConnectionLost && state.Connection.awaits(state.Planning.Connection, Connected) {
		return loseConnection(state, event.Problem)
	}
	return state, nil
}

// planColumns are the columns of a plan. The steps come last, because they need
// the most room.
var planColumns = []struct {
	name  string
	value func(db.Step) db.Value
}{
	{"rows", func(s db.Step) db.Value { return s.Rows }},
	{"cost", func(s db.Step) db.Value { return s.Cost }},
	{"step", func(s db.Step) db.Value {
		return db.Value{Kind: db.Text, Text: strings.Repeat("  ", s.Depth) + s.Text}
	}},
}

// planTable lays out a plan as a table, without columns that the database says
// nothing about.
func planTable(steps []db.Step) db.Result {
	result := db.Result{Rows: make([][]db.Value, len(steps))}
	for _, column := range planColumns {
		known := func(s db.Step) bool { return column.value(s).Kind != db.Null }
		if !slices.ContainsFunc(steps, known) {
			continue
		}
		result.Columns = append(result.Columns, column.name)
		for i, step := range steps {
			result.Rows[i] = append(result.Rows[i], column.value(step))
		}
	}
	return result
}

// currentSyntax is that of the current connection, if there is one.
func currentSyntax(state State) sqltext.Syntax {
	if !state.Connection.familiar() {
		return sqltext.Syntax{}
	}
	return currentProfile(state).Syntax
}
