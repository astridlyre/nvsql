package app

import (
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// Confirmation is what happens only if the user says so: a statement, leaving a
// transaction, or deleting a saved query.
type Confirmation struct {
	Leaving    Leaving // empty for a statement
	Deleting   string  // the file of a saved query; empty for anything else
	Connection int     // the one it is meant for
	Statement  string
	Place      Place
	Several    bool   // it is a text with more than one
	Summary    string // the statement on one line, what they are, or a name
}

// Asking says whether we wait for a yes or a no.
func Asking(state State) bool { return state.Confirmation != (Confirmation{}) }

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

// askAll is ask for a text with several statements.
func askAll(state State, text string, place Place, count, changing int) State {
	state = ask(state, text, place)
	state.Confirmation.Several = true
	state.Confirmation.Summary = grid.Count(count, "statement") + ", " + grid.Digits(changing) + " of which may change something"
	return state
}

// confirm runs the statement we asked about, on the connection it was meant
// for.
func confirm(state State) (State, []Effect) {
	asked := state.Confirmation
	state.Confirmation = Confirmation{}
	if asked.Leaving != "" {
		state.Connection.Released = true
		return left(state, asked.Leaving)
	}
	if asked.Deleting != "" {
		return state, []Effect{DeleteQuery{Path: asked.Deleting, Name: asked.Summary}}
	}
	if !state.Connection.awaits(asked.Connection, Connected) {
		state.Notice = "Not connected any more, so it did not run."
		return state, nil
	}
	if asked.Several {
		return runAll(state, asked.Statement, asked.Place)
	}
	return run(state, asked.Statement, asked.Place)
}

func decline(state State) State {
	if state.Confirmation.Leaving != "" {
		return stay(state)
	}
	state.Notice = "Not run."
	if state.Confirmation.Deleting != "" {
		state.Notice = "Not deleted."
	}
	state.Confirmation = Confirmation{}
	return state
}
