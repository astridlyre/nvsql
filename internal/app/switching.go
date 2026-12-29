package app

import "flat9.dev/nvsql/internal/db"

// Choice is the list of connections, in place of the tree of the open one.
type Choice struct {
	Open bool
	From Node // the line of the tree to go back to
}

// ListsConnections says whether the sidebar lists the connections. Otherwise it
// shows what is in the database.
func ListsConnections(state State) bool {
	return state.Choice.Open || !state.Connection.familiar()
}

// offerConnections lists the connections. The open one stays open.
func offerConnections(state State) State {
	if ListsConnections(state) {
		return state
	}
	state.Choice = Choice{Open: true, From: state.Selected}
	state.Selected = Node{Profile: state.Connection.Profile}
	return state
}

// keepConnection goes back to the tree.
func keepConnection(state State) State {
	if state.Choice.Open {
		state.Selected, state.Choice = state.Choice.From, Choice{}
	}
	return state
}

// fitChoice ends the choice once the user is elsewhere, or the connection is not
// there to go back to.
func fitChoice(state State) State {
	if !state.Connection.familiar() {
		state.Choice = Choice{}
		return state
	}
	if state.Focus != Sidebar {
		return keepConnection(state)
	}
	return state
}

// disconnect closes the connection and lists all of them. The queries stay in the
// editor, which saves them, until another connection brings its own.
func disconnect(state State) (State, []Effect) {
	old := state.Connection
	state, effects := closeSession(state)
	state.Connection = Connection{ID: old.ID + 1, Profile: old.Profile} // another ID, so what still ends there keeps nobody waiting
	state.Selected = Node{Profile: old.Profile}
	return state, effects
}

// closeSession ends the connection and what depends on it.
func closeSession(state State) (State, []Effect) {
	var effects []Effect
	if state.Connection.active() {
		effects = append(effects, CloseConnection{ID: state.Connection.ID})
	}
	if state.Run.active() { // closing the connection ends it
		state.Run.Status = Cancelled
		if inBatch(state) {
			state = drawOverview(keepRun(state))
		}
	}
	state.Schema, state.Detail.Open = db.Schema{}, false
	return state, effects
}
