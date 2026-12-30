package app

import (
	"slices"
	"strings"
	"time"
	"unicode"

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
	ID         int         // tells the answers to different queries apart
	Title      string      // of a look into a table; empty for what the user ran
	Table      db.Object   // the one these are rows of, if that is known
	Origins    []db.Origin // of each column, once we have asked
	Profile    string      // the connection it ran on
	Connection int         // its ID
	Statement  string
	Place      Place // of the statement
	Status     RunStatus
	Problem    string
	Took       time.Duration
	Result     db.Result
	Total      int   // the rows there are, if more than we read; 0 if unknown
	Widths     []int // of the result's columns, in cells

	Widest      int    // the most cells a column can take, or 0 for the usual
	Notes       string // the name of the column that says what to look at
	HideNull    bool   // null means only that there is nothing to tell
	Row, Column int    // the cursor
	Top, Left   int    // the first row and column in sight
}

// queryLimit keeps a careless SELECT from filling the memory.
var queryLimit = db.Limit{Rows: 1000, Bytes: 64 << 20}

func (r Run) active() bool { return r.Status == Running || r.Status == Cancelling }

// requestQuery runs, explains or measures what the user pointed at in the editor.
func requestQuery(state State, event QueryRequested) (State, []Effect) {
	if Asking(state) || state.Saving.Open { // the answer must not be to something else than was read
		return state, nil
	}
	if outdated(state, event.Queries) {
		state.Notice = "Nothing done: that was for the connection before."
		return state, nil
	}
	statement, start := strings.TrimSpace(event.Text), len(event.Text)-len(strings.TrimLeftFunc(event.Text, unicode.IsSpace))
	var pieces []sqltext.Piece // of a selection
	switch familiar := state.Connection.familiar(); {
	case familiar && !event.Selected:
		statement, start = sqltext.Find(event.Text, event.Cursor, currentProfile(state).Syntax)
	case familiar:
		pieces = sqltext.Pieces(statement, currentProfile(state).Syntax)
	}
	if len(pieces) == 1 {
		statement, start = pieces[0].Text, start+pieces[0].Start
	}
	place := event.Place
	if place.Buffer != 0 {
		place.At += start
	}
	switch reason := occupied(state); {
	case reason != "":
		state.Notice = reason
		return state, nil
	case !state.Connection.familiar():
		state.Notice = "Not connected. Choose a connection in the sidebar."
		return state, nil
	case statement == "":
		state.Notice = "No statement here to " + string(event.For) + "."
		return state, nil
	case len(pieces) > 1:
		return requestAll(state, statement, place, pieces, event.For)
	case event.For != ToRun:
		return requestPlan(state, statement, place, event.For == ToMeasure)
	case state.Connection.Status != Connected:
		state, effects, _ := reopenFor(state, nextStatement(statement, place, currentProfile(state).Syntax))
		return state, effects
	case state.PromptForMutations && sqltext.Changes(statement, currentProfile(state).Syntax):
		return ask(state, statement, place), nil
	}
	return run(state, statement, place)
}

// use is something that may be using a session.
type use struct {
	active     bool
	connection int
	says       string
	stop       func(State) (State, []Effect)
}

func uses(state State) []use {
	return []use{
		{state.Run.active(), state.Connection.ID, "A query is still running.", cancelQuery},
		{state.Planning.Active, state.Planning.Connection, "A plan is still being made.", stopPlanning},
		{state.Exporting.Active, state.Exporting.Connection, "An export is still running.", stopExporting},
		{state.Tracing.Active, state.Tracing.Connection, "Still finding out where these columns are from.", stopTracing},
	}
}

// stop ends the first of them, if there is one.
func stop(state State) (State, []Effect) {
	for _, use := range uses(state) {
		if use.active {
			return use.stop(state)
		}
	}
	return state, nil
}

func stopExporting(state State) (State, []Effect) {
	return state, []Effect{CancelExport{ID: state.Exporting.ID}}
}

func stopTracing(state State) (State, []Effect) {
	return state, []Effect{CancelTrace{ID: state.Tracing.ID}}
}

// stoppable says whether there is something for ctrl+c to stop.
func stoppable(state State) bool {
	return slices.ContainsFunc(uses(state), func(u use) bool { return u.active })
}

// using says what uses the session right now, or "".
func using(state State) string {
	for _, use := range uses(state) {
		if use.active && use.connection == state.Connection.ID {
			return use.says
		}
	}
	return ""
}

// occupied says what keeps the session from running something, or "".
func occupied(state State) string {
	if use := using(state); use != "" {
		return use + " ctrl+c cancels it."
	}
	return ""
}

// requestAll is requestQuery for a text with several statements.
func requestAll(state State, text string, place Place, pieces []sqltext.Piece, purpose Purpose) (State, []Effect) {
	changing := 0
	for _, piece := range pieces {
		if sqltext.Changes(piece.Text, currentProfile(state).Syntax) {
			changing++
		}
	}
	switch {
	case purpose != ToRun:
		state.Notice = "Select one statement to " + string(purpose) + ". These are " + grid.Digits(len(pieces)) + "."
		return state, nil
	case len(pieces) > longestBatch:
		state.Notice = "Not run: " + grid.Count(len(pieces), "statement") + ". The most at once is " + grid.Digits(longestBatch) + "."
		return state, nil
	case state.Connection.Status != Connected:
		state, effects, _ := reopenFor(state, Next{Statement: text, Several: true, Place: place})
		if changing > 0 {
			state.Connection.Next = Next{Held: true}
		}
		return state, effects
	case state.PromptForMutations && changing > 0:
		return askAll(state, text, place, len(pieces), changing), nil
	}
	return runAll(state, text, place)
}

// run runs a statement of the user, in place of whatever ran before.
func run(state State, statement string, place Place) (State, []Effect) {
	state.Behind, state.Batch = nil, Batch{}
	return start(state, Run{Statement: statement, Place: place}, queryLimit)
}

// start runs what a Run says: the user's own statement, or a look with a title.
func start(state State, what Run, limit db.Limit) (State, []Effect) {
	state.ResultsHidden, state.Detail.Open = false, false
	state.Runs++
	if reshapes(what.Statement, currentProfile(state).Syntax) {
		state.Moved = state.Runs
	}
	state.Run = Run{
		ID: state.Runs, Profile: currentProfile(state).Name, Connection: state.Connection.ID, Status: Running,
		Statement: what.Statement, Place: what.Place, Title: what.Title, Table: what.Table,
	}
	return state, []Effect{RunQuery{
		ID: state.Run.ID, Connection: state.Connection.ID, Statement: what.Statement, Limit: limit, Guarded: what.Title != "",
	}}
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
	state = learnTransaction(state, event.Transaction)
	stop := state.Run.Status == Cancelling
	state.Run.Status, state.Run.Took = Succeeded, event.Took
	state.Run.Result, state.Run.Widths = event.Result, grid.Widths(event.Result)
	if inBatch(state) {
		return answeredInBatch(state, stop)
	}
	state, effects := reloadSchema(state)
	return state, append(effects, countRows(state)...)
}

func queryFailed(state State, event QueryFailed) (State, []Effect) {
	if !state.Run.active() || state.Run.ID != event.ID {
		return state, nil
	}
	before, fine := InTransaction(state), !TransactionFailed(state)
	state = learnTransaction(state, event.Transaction)
	state.Run.Status, state.Run.Took, state.Run.Problem = Failed, event.Took, event.Problem
	if event.Cancelled {
		state.Run.Status = Cancelled
		if fine && TransactionFailed(state) {
			state.Notice = "Stopping it made the transaction fail."
		}
	}
	var effects []Effect
	if inBatch(state) {
		state, effects = answeredInBatch(state, true)
	}
	if event.Undone && before {
		state.Notice = "That undid the whole transaction, not only this statement."
	}
	var more []Effect
	switch {
	case event.ConnectionLost:
		state, more = loseConnection(state, event.Problem)
	case !event.Cancelled:
		more = markMistake(state, state.Run, event.Mistake)
	}
	return state, append(effects, more...)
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

// recount counts for a result that comes back into sight, if nobody has.
func recount(state State) []Effect {
	if state.Run.Total > 0 || state.Run.Status != Succeeded || !state.Connection.awaits(state.Run.Connection, Connected) || busy(state) {
		return nil
	}
	return countRows(state)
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
	return []Effect{OpenQueries{Path: queriesPath(state), Adapter: currentProfile(state).Adapter}}
}

// outdated says whether a request comes from an editor that hasn't heard yet of the
// current connection. By its queries we know which one it was for. They stay the same
// when a lost connection comes back.
func outdated(state State, queries string) bool {
	return queries != "" && queries != queriesPath(state)
}

func queriesPath(state State) string { return fileFor(state, state.QueryDir, ".sql") }
