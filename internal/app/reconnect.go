package app

import (
	"time"

	"flat9.dev/nvsql/internal/sqltext"
)

// Next is what made us connect again, to be done once that worked.
type Next struct {
	Statement string // changes nothing, so it can run without another look
	Several   bool   // it is a text with more than one
	Held      bool   // there was one that may change something, and it won't run
	Plan      string // the statement to explain
	Measure   bool   // and to run, for the real numbers
	Place     Place  // of either
	Aspect    Aspect // to show of Node
	Node      Node
	Enter     bool // and to go to what it shows
	Jump      Jump
}

// heartbeat is the time between two checks of an idle connection.
const heartbeat = 30 * time.Second

// retries are the pauses before each attempt to connect again. After the last
// one we wait for the user.
var retries = []time.Duration{0, time.Second, 3 * time.Second, 10 * time.Second, 30 * time.Second}

// busy says whether something uses the session, which then finds out by itself
// that the connection is gone.
func busy(state State) bool {
	return state.Run.active() || state.Planning.Active && state.Planning.Connection == state.Connection.ID ||
		state.Exporting.Active && state.Exporting.Connection == state.Connection.ID
}

func checkConnection(state State, id int) []Effect {
	if !state.Connection.awaits(id, Connected) || busy(state) {
		return nil
	}
	return []Effect{CheckConnection{ID: id, Runs: state.Runs}}
}

// checkDue also asks for the next check, as long as there is a connection.
func checkDue(state State, id int) []Effect {
	if !state.Connection.awaits(id, Connected) {
		return nil
	}
	return append(checkConnection(state, id), beat(id))
}

func beat(id int) Effect { return Later{After: heartbeat, Event: CheckDue{ID: id}} }

func connectionChecked(state State, event ConnectionChecked) (State, []Effect) {
	switch {
	case !state.Connection.awaits(event.ID, Connected) || busy(state):
		return state, nil
	case event.Problem == "" && event.Runs == state.Runs:
		return learnTransaction(state, event.Transaction), nil
	case event.Problem == "":
		return state, nil
	}
	return loseConnection(state, event.Problem)
}

// loseConnection keeps what we know of the database, and connects again at once
// if the user wants that.
func loseConnection(state State, problem string) (State, []Effect) {
	effects := []Effect{CloseConnection{ID: state.Connection.ID}}
	state.Connection.Lost = InTransaction(state)
	state.Connection.Status, state.Connection.Problem = Dropped, problem
	if currentProfile(state).AutoReconnect {
		state.Connection.Attempt = 1
		state, open := reopen(state, Next{})
		return state, append(effects, open...)
	}
	state.Notice = "Lost the connection. The next query connects again."
	if state.Connection.Lost {
		state.Notice = "Lost the connection and the open transaction. The next query connects again."
	}
	return state, effects
}

// reopen connects again to the same database, as a new connection.
func reopen(state State, next Next) (State, []Effect) {
	old := state.Connection
	state.Connection = Connection{ID: old.ID + 1, Profile: old.Profile, Reopening: true, Attempt: old.Attempt, Next: next, Lost: old.Lost}
	return dial(state)
}

// reopenFor connects again because the user wants to do something. It is false
// if that isn't the way to get a connection now.
func reopenFor(state State, next Next) (State, []Effect, bool) {
	switch c := state.Connection; {
	case c.Status == Dropped:
		state, effects := reopen(state, next)
		return state, effects, true
	case c.Reopening:
		state.Connection.Next = next
		state.Notice = "Still connecting."
		return state, nil, true
	}
	return state, nil, false
}

// nextStatement decides what becomes of a statement that has to wait for a new
// session. That one lacks the transaction, the temporary tables and the current
// database a change may count on, so changes wait for another look.
func nextStatement(statement string, place Place, syntax sqltext.Syntax) Next {
	if sqltext.Changes(statement, syntax) {
		return Next{Held: true}
	}
	return Next{Statement: statement, Place: place}
}

// reopened goes on with what we connected for.
func reopened(state State, next Next) (State, []Effect) {
	state.Notice = "Reconnected, in a new session."
	if state.Connection.Lost {
		state.Notice, state.Connection.Lost = "Reconnected. The open transaction was lost.", false
	}
	switch {
	case next.Held:
		state.Notice = "Reconnected, but not run: this session has no transaction or temporary tables yet."
	case next.Several:
		return runAll(state, next.Statement, next.Place)
	case next.Statement != "":
		return run(state, next.Statement, next.Place)
	case next.Plan != "":
		return explain(state, next.Plan, next.Place, next.Measure)
	case next.Jump != (Jump{}):
		if now, _ := jumpFrom(state); state.Focus == Results && now == next.Jump { // still at that value
			return jumpToRow(state)
		}
	case next.Aspect != "" && state.Focus == Sidebar && state.Selected == next.Node:
		return inspect(state, next.Aspect, next.Enter)
	}
	return state, nil
}

// reopenFailed tries again after a pause, unless it was the user who asked.
func reopenFailed(state State, problem string) (State, []Effect) {
	c := &state.Connection // our own copy
	c.Status, c.Problem = Dropped, problem
	if c.Attempt > 0 && c.Attempt < len(retries) {
		c.Attempt++
		return state, []Effect{Later{After: retries[c.Attempt-1], Event: RetryDue{ID: c.ID}}}
	}
	c.Attempt, c.Next = 0, Next{}
	state.Notice = "Could not reconnect. The next query tries again."
	return state, nil
}

func retryDue(state State, id int) (State, []Effect) {
	if !state.Connection.awaits(id, Dropped) || state.Connection.Attempt == 0 {
		return state, nil
	}
	return reopen(state, state.Connection.Next)
}

// trying says whether we are connecting, or will after a pause.
func trying(c Connection) bool {
	return c.Status == FindingPassword || c.Status == Connecting || c.Status == Dropped && c.Attempt > 0
}

// giveUp stops connecting, also in the pause between two attempts.
func giveUp(state State) (State, []Effect) {
	c := state.Connection
	if !trying(c) {
		return cancelQuery(state) // the focus stays here while a table loads
	}
	stopped := Connection{ID: c.ID, Profile: c.Profile}
	if c.Reopening || c.Status == Dropped {
		stopped.Status, stopped.Problem = Dropped, c.Problem
	}
	state.Connection = stopped
	state.Notice = "Stopped connecting."
	if c.Status == Dropped { // in a pause
		return state, nil
	}
	return state, []Effect{CloseConnection{ID: c.ID}}
}

// reconnects says whether a line of the sidebar is that of a dropped
// connection, where Enter means to connect again.
func reconnects(state State, at Node) bool {
	return state.Connection.Status == Dropped && at == Node{Profile: state.Connection.Profile}
}
