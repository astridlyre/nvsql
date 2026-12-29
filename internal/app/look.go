package app

import "flat9.dev/nvsql/internal/db"

// lookInto shows the rows of a table. It is a query like any other, so its rows can
// be counted, copied and exported, but the result of the user's own query stays
// behind it, and the focus stays in the sidebar.
func lookInto(state State, table db.Object) (State, []Effect) {
	statement := currentProfile(state).Syntax.Browsing(table.Namespace, table.Name)
	switch reason := occupied(state); {
	case reason != "":
		state.Notice = reason
		return state, nil
	case statement == "":
		state.Notice = "There is no way yet to show the rows of a table in this database."
		return state, nil
	}
	behind := state.Run
	if behind.Title != "" { // a look too
		behind = state.Behind
	}
	state.Batch.Covered = state.Batch.Covered || state.Batch.Shown
	state.Batch.Shown = false
	state, effects := start(state, statement, Place{}, queryLimit)
	state.Run.Title, state.Behind = table.Name, behind
	return showResults(state), effects
}

// endLook goes back to the user's own result.
func endLook(state State) (State, []Effect) {
	if state.Run.active() { // it has the session until it answers
		state.Notice = "Still loading. ctrl+c cancels it."
		return state, nil
	}
	state.Run, state.Behind = state.Behind, Run{}
	if state.Run.Status == NotRun {
		return hideResults(state, Sidebar), nil
	}
	if state.Batch.Covered {
		state.Batch.Shown, state.Batch.Covered = true, false
		return state, nil
	}
	return state, recount(state) // the look stopped it
}

// showResults makes sure that the results can be seen. The focus stays, so that
// the next table is only a key away, unless there is no room for both.
func showResults(state State) State {
	state.ResultsHidden = false
	if _, visible := insideOf(state, Results); !visible {
		return focus(state, Results)
	}
	return state
}

// hideResults leaves a pane that has nothing left to show.
func hideResults(state State, to Pane) State {
	if state.Focus == Results {
		state = focus(state, to)
	}
	return setHidden(state, Results, true)
}
