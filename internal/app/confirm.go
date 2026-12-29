package app

import "flat9.dev/nvsql/internal/sqltext"

// Confirmation is a statement that runs only if the user says so.
type Confirmation struct {
	Connection int // the one it is meant for
	Statement  string
	Place      Place
	Summary    string // the statement on one line
}

// Asking says whether we wait for a yes or a no.
func Asking(state State) bool { return state.Confirmation.Statement != "" }

func ask(state State, statement string, place Place) State {
	state.Confirmation = Confirmation{
		Connection: state.Connection.ID,
		Statement:  statement,
		Place:      place,
		Summary:    sqltext.OneLine(statement, currentProfile(state).Syntax),
	}
	state.PendingKeys, state.Notice = "", "" // the next key is the answer
	return state
}

// confirm runs the statement we asked about, on the connection it was meant
// for.
func confirm(state State) (State, []Effect) {
	asked := state.Confirmation
	state.Confirmation = Confirmation{}
	if !state.Connection.awaits(asked.Connection, Connected) {
		state.Notice = "Not connected any more, so it did not run."
		return state, nil
	}
	return run(state, asked.Statement, asked.Place)
}

func decline(state State) State {
	state.Confirmation = Confirmation{}
	state.Notice = "Not run."
	return state
}
