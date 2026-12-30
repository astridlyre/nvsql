package app

import (
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// Cell is a value in a result.
type Cell struct{ Run, Row, Column int }

func cellOf(run Run) Cell { return Cell{Run: run.ID, Row: run.Row, Column: run.Column} }

// Tracing is a question on its way: which tables the columns of a result are
// from. It keeps the session of a connection busy.
type Tracing struct {
	ID         int
	Active     bool
	Connection int
	From       Cell // where the user wants to jump from
}

func (t Tracing) awaits(id int) bool { return t.Active && t.ID == id }

// untraced says whether we have yet to ask where the columns of the current
// result are from. The names alone don't tell: "select id as customer_id".
func untraced(run Run) bool { return run.Table == (db.Object{}) && run.Origins == nil }

// untraceable says why we can't ask, if so. The database may work out parts of
// the statement to answer, so that has to be harmless.
func untraceable(state State) string {
	run, syntax := state.Run, currentProfile(state).Syntax
	first := sqltext.FirstWord(run.Statement, syntax)
	switch {
	case len(syntax.Traced) == 0:
		return "nvsql can't tell yet which tables these columns are from in this kind of database."
	case !slices.Contains(syntax.Traced, first):
		return "The rows of " + grid.Clean(strings.ToUpper(first)) + " don't lead to others."
	case moved(state):
		return "Names may mean something else since this ran. Run it again first."
	case syntax.TracesUnrun || sqltext.Repeatable(run.Statement, syntax):
		return ""
	}
	if name := sqltext.Unfamiliar(run.Statement, syntax); name != "" && !sqltext.Changes(run.Statement, syntax) {
		return "This calls " + grid.Clean(name) + "(), which may change something, so nvsql can't look into it again."
	}
	return "This statement may change something, so nvsql can't look into it again."
}

// moved says whether the names in the current statement may stand for other
// tables by now: something was created or dropped, or USE chose another database.
// A new session is back in the first one.
func moved(state State) bool {
	if state.Run.Connection != state.Connection.ID {
		return state.Moved > 0
	}
	return state.Run.ID <= state.Moved
}

// trace asks where the columns are from, to jump from the selected value then.
func trace(state State) (State, []Effect) {
	if reason := untraceable(state); reason != "" {
		state.Notice = reason
		return state, nil
	}
	if again, effects, ok := reopenFor(state, Next{Trace: cellOf(state.Run)}); ok {
		return again, effects
	}
	if reason := occupied(state); reason != "" {
		state.Notice = reason
		return state, nil
	}
	state.Questions++
	state.Tracing = Tracing{ID: state.Questions, Active: true, Connection: state.Connection.ID, From: cellOf(state.Run)}
	return state, []Effect{Trace{
		ID: state.Questions, Connection: state.Connection.ID, Statement: state.Run.Statement, Columns: len(state.Run.Result.Columns),
	}}
}

// at says whether the user is still at a value.
func at(state State, cell Cell) bool {
	return state.Focus == Results && !state.Detail.Open && !state.Batch.Shown && cellOf(state.Run) == cell
}

func traced(state State, event Traced) (State, []Effect) {
	if !state.Tracing.awaits(event.ID) {
		return state, nil
	}
	state.Tracing.Active = false
	if state.Run.ID != state.Tracing.From.Run {
		return state, nil
	}
	if len(event.Origins) != len(state.Run.Result.Columns) {
		state.Notice = "The database didn't tell where these columns are from."
		return state, nil
	}
	state.Run.Origins = event.Origins
	if !at(state, state.Tracing.From) {
		return state, nil
	}
	return jumpToRow(state)
}

func traceFailed(state State, event TraceFailed) (State, []Effect) {
	if !state.Tracing.awaits(event.ID) {
		return state, nil
	}
	state.Tracing.Active = false
	switch {
	case event.ConnectionLost && state.Connection.awaits(state.Tracing.Connection, Connected):
		return loseConnection(state, event.Problem)
	case event.Cancelled:
		state.Notice = "Cancelled."
	default:
		state.Notice = "Can't tell where this is from: " + event.Problem
	}
	return state, nil
}

// mayRefer guesses by the name of the selected column. It is for the hint only,
// and quick, because every key press asks.
func mayRefer(state State) bool {
	if _, reason := cellFrom(state); reason != "" || !untraced(state.Run) || moved(state) {
		return false
	}
	syntax := currentProfile(state).Syntax
	if !slices.Contains(syntax.Traced, sqltext.FirstWord(state.Run.Statement, syntax)) {
		return false
	}
	column := state.Run.Result.Columns[state.Run.Column]
	return slices.ContainsFunc(state.Schema.Tables, func(t db.Table) bool {
		_, ok := keyFrom(t, column)
		return ok
	})
}
