package app

import "flat9.dev/nvsql/internal/db"

// lookInto shows the rows of a table. The focus stays in the sidebar.
func lookInto(state State, table db.Object) (State, []Effect) {
	behind := []Run{state.Run}
	if state.Run.Title != "" { // a look too, so the user's own result is below it
		behind = state.Behind[:1]
	}
	return lookAt(state, table, currentProfile(state).Syntax.Browsing(table.Namespace, table.Name), behind)
}

// lookAt shows rows of a table. It is a query like any other, so they can be
// counted, copied and exported, but behind it waits what esc leads back to.
func lookAt(state State, table db.Object, statement string, behind []Run) (State, []Effect) {
	switch reason := occupied(state); {
	case reason != "":
		state.Notice = reason
		return state, nil
	case statement == "":
		state.Notice = "There is no way yet to show the rows of a table in this database."
		return state, nil
	}
	state.Batch.Covered = state.Batch.Covered || state.Batch.Shown
	state.Batch.Shown = false
	state, effects := start(state, statement, Place{}, queryLimit)
	state.Run.Title, state.Run.Table, state.Behind = table.Name, table, behind
	return showResults(state), effects
}

// endLook goes back to the look before, or to the user's own result.
func endLook(state State) (State, []Effect) {
	if state.Run.active() { // it has the session until it answers
		state.Notice = "Still loading. ctrl+c cancels it."
		return state, nil
	}
	last := len(state.Behind) - 1
	state.Run, state.Behind = state.Behind[last], state.Behind[:last]
	if state.Run.Status == NotRun {
		return hideResults(state, Sidebar), nil
	}
	if state.Batch.Covered && last == 0 {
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
