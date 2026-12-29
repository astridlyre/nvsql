package app

import (
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// RunStatus says how far a query has come.
type RunStatus string

const (
	NotRun     RunStatus = ""
	Running    RunStatus = "running"
	Cancelling RunStatus = "cancelling" // asked to stop, no answer yet
	Succeeded  RunStatus = "succeeded"
	Failed     RunStatus = "failed"
	Cancelled  RunStatus = "cancelled"
)

// Run is the last query and what came of it.
type Run struct {
	ID         int    // tells the answers to different queries apart
	Profile    string // the connection it ran on
	Connection int    // its ID
	Statement  string
	Status     RunStatus
	Problem    string
	Took       time.Duration
	Result     db.Result
	Total      int   // the rows there are, if more than we read; 0 if unknown
	Widths     []int // of the result's columns, in cells

	Widest      int // the most cells a column can take, or 0 for the usual
	Row, Column int // the cursor
	Top, Left   int // the first row and column in sight
}

// queryLimit keeps a careless SELECT from filling the memory.
var queryLimit = db.Limit{Rows: 1000, Bytes: 64 << 20}

func (r Run) active() bool { return r.Status == Running || r.Status == Cancelling }

// requestQuery runs or explains what the user pointed at in the editor.
func requestQuery(state State, event QueryRequested) (State, []Effect) {
	if Asking(state) || state.Saving.Open { // the answer must not be to something else than was read
		return state, nil
	}
	statement := strings.TrimSpace(event.Text)
	if !event.Selected && state.Connection.familiar() {
		statement = sqltext.At(event.Text, event.Cursor, currentProfile(state).Syntax)
	}
	purpose, problem := "run", ""
	if event.Explain {
		purpose, problem = "explain", explainable(statement, currentSyntax(state))
	}
	switch {
	case state.Run.active():
		state.Notice = "A query is still running. ctrl+c cancels it."
		return state, nil
	case state.Planning.Active && state.Planning.Connection == state.Connection.ID:
		state.Notice = "A plan is still being made. ctrl+c cancels it."
		return state, nil
	case state.Exporting.Active && state.Exporting.Connection == state.Connection.ID:
		state.Notice = "An export is still running. ctrl+c cancels it."
		return state, nil
	case !state.Connection.familiar():
		state.Notice = "Not connected. Choose a connection in the sidebar."
		return state, nil
	case statement == "":
		state.Notice = "No statement here to " + purpose + "."
		return state, nil
	case problem != "":
		state.Notice = problem
		return state, nil
	case event.Explain && state.Connection.Status != Connected:
		state, effects, _ := reopenFor(state, Next{Plan: statement})
		return state, effects
	case event.Explain:
		return explain(state, statement)
	case state.Connection.Status != Connected:
		state, effects, _ := reopenFor(state, nextStatement(statement, currentProfile(state).Syntax))
		return state, effects
	case state.PromptForMutations && sqltext.Changes(statement, currentProfile(state).Syntax):
		return ask(state, statement), nil
	}
	return run(state, statement)
}

func run(state State, statement string) (State, []Effect) {
	state.ResultsHidden, state.Detail.Open = false, false
	state.Run = Run{ID: state.Run.ID + 1, Profile: currentProfile(state).Name, Connection: state.Connection.ID, Statement: statement, Status: Running}
	return state, []Effect{RunQuery{ID: state.Run.ID, Connection: state.Connection.ID, Statement: statement, Limit: queryLimit}}
}

func cancelQuery(state State) (State, []Effect) {
	if state.Run.Status != Running {
		return state, nil
	}
	state.Run.Status = Cancelling
	return state, []Effect{CancelQuery{ID: state.Run.ID}}
}

func queryFinished(state State, event QueryFinished) (State, []Effect) {
	if !state.Run.active() || state.Run.ID != event.ID {
		return state, nil
	}
	state.Run.Status, state.Run.Took = Succeeded, event.Took
	state.Run.Result, state.Run.Widths = event.Result, grid.Widths(event.Result)
	state, effects := reloadSchema(state)
	return state, append(effects, countRows(state)...)
}

func queryFailed(state State, event QueryFailed) (State, []Effect) {
	if !state.Run.active() || state.Run.ID != event.ID {
		return state, nil
	}
	state.Run.Status, state.Run.Took, state.Run.Problem = Failed, event.Took, event.Problem
	if event.Cancelled {
		state.Run.Status = Cancelled
	}
	if !event.ConnectionLost {
		return state, nil
	}
	return loseConnection(state, event.Problem)
}

// countRows finds out how many rows there are if we haven't read them all, but
// only if running the statement again does no harm.
func countRows(state State) []Effect {
	run := state.Run
	if !run.Result.Truncated || !currentProfile(state).CountRows || !sqltext.Repeatable(run.Statement, currentProfile(state).Syntax) {
		return nil
	}
	return []Effect{CountRows{
		Run: run.ID, Connection: run.Connection, Statement: run.Statement, Columns: len(run.Result.Columns), Within: countPatience,
	}}
}

// columnMoves says where each action moves the cursor. The result may lie
// outside the row.
var columnMoves = map[keymap.Action]func(at, last int) int{
	keymap.NextColumn:     func(at, _ int) int { return at + 1 },
	keymap.PreviousColumn: func(at, _ int) int { return at - 1 },
	keymap.FirstColumn:    func(_, _ int) int { return 0 },
	keymap.LastColumn:     func(_, last int) int { return last },
}

func moveColumn(state State, action keymap.Action) State {
	run := shown(&state) // our own copy
	last := len(run.Result.Columns) - 1
	run.Column = clamp(columnMoves[action](run.Column, last), last)
	return state
}

// clamp keeps an index within a list, or at 0 if the list is empty.
func clamp(index, last int) int { return max(min(index, last), 0) }

// fitResults scrolls the results so that the cursor is in sight.
func fitResults(state State) State {
	inside, visible := insideOf(state, Results)
	if !visible {
		return state
	}
	run := shown(&state) // our own copy
	run.Top = grid.ScrollRows(run.Top, run.Row, inside.Height-HeaderHeight, len(run.Result.Rows))
	run.Left = grid.ScrollColumns(run.Left, run.Column, run.Widths, inside.Width-2*grid.Pad)
	return state
}

// openQueries shows the queries file of the current connection.
func openQueries(state State) []Effect {
	if state.QueryDir == "" || state.Connection.ID == 0 || state.Editor.Status != EditorRunning {
		return nil
	}
	profile := currentProfile(state)
	name := url.PathEscape(profile.Name) + ".sql" // a name may contain slashes
	return []Effect{OpenQueries{Path: filepath.Join(state.QueryDir, name), Adapter: profile.Adapter}}
}
