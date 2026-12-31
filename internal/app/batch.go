package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// Batch is several statements that run one after the other. Each has a Run; the
// one that is running, or that the user has opened, is also State.Run.
type Batch struct {
	Runs    []Run // all of them, in order; those not reached have no status
	At      int   // the one that is also State.Run
	Shown   bool  // the overview is in the results pane, not one of the results
	Covered bool  // it was, until a look into a table
	View    Run   // the overview, as a table with one row per statement
}

const (
	// longestBatch keeps the overview quick. A bigger file is one for other tools.
	longestBatch = 1000
	// widestOutcome keeps a long message from pushing the statements out of
	// sight, in cells. Opening the statement shows all of it.
	widestOutcome = 40
)

// overviewColumns are those of Batch.View. The statements come last, because
// they need the most room.
var overviewColumns = []string{"#", "outcome", "time", "statement"}

// runAll runs the statements in a text, each after the one before has worked.
func runAll(state State, text string, place Place) (State, []Effect) {
	batch := Batch{Shown: true}
	for _, piece := range sqltext.Pieces(text, currentProfile(state).Syntax) {
		at := place
		if at.Buffer != 0 {
			at.At += piece.Start
		}
		batch.Runs = append(batch.Runs, Run{Statement: piece.Text, Place: at})
	}
	state.Batch, state.Behind = batch, nil
	state = drawOverview(state)
	state, effects := runNext(state, 0)
	return drawOverview(state), effects
}

func runNext(state State, next int) (State, []Effect) {
	limit := queryLimit
	limit.Bytes /= len(state.Batch.Runs) // all results stay in memory
	statement := state.Batch.Runs[next]
	state, effects := start(state, statement, limit)
	follow := state.Batch.View.Row == state.Batch.At
	state.Batch.At = next
	state = keepRun(state)
	if follow { // unless the user is looking at another one
		state.Batch.View.Row = next
	}
	return state, effects
}

// inBatch says whether the current run is one of several.
func inBatch(state State) bool {
	return len(state.Batch.Runs) > 0 && state.Batch.Runs[state.Batch.At].ID == state.Run.ID
}

// keepRun puts the current run back among the others, and brings its row of the
// overview up to date.
func keepRun(state State) State {
	b := &state.Batch // our own copy
	b.Runs = slices.Clone(b.Runs)
	b.Runs[b.At] = state.Run
	return redrawStatement(state, b.At)
}

// answeredInBatch goes on after an answer to the current run: with the next
// statement, unless this one failed or the user wants to stop.
func answeredInBatch(state State, stop bool) (State, []Effect) {
	state = keepRun(state)
	runs, at := state.Batch.Runs, state.Batch.At
	effects := noteOutcome(state.Run)
	if !stop && at+1 < len(runs) {
		state, more := runNext(state, at+1)
		return state, append(effects, more...)
	}
	if left := len(runs) - at - 1; left > 0 {
		state = drawOverview(state) // the others won't any more
		state.Notice = fmt.Sprintf("Stopped at %d of %d. The rest did not run.", at+1, len(runs))
	}
	syntax := currentProfile(state).Syntax
	if state.Connection.Status == Connected && slices.ContainsFunc(runs, func(r Run) bool { return r.Status == Succeeded && reshapes(r.Statement, syntax) }) {
		loading, load := loadSchema(state)
		state, effects = loading, append(effects, load...)
	}
	if stop {
		return state, effects
	}
	withRows := -1
	for i, run := range runs {
		switch {
		case len(run.Result.Columns) == 0:
		case withRows >= 0:
			return state, effects // more than one: the user chooses
		default:
			withRows = i
		}
	}
	if withRows < 0 {
		return state, effects
	}
	state.Batch.View.Row = withRows
	state, more := openStatement(state)
	return state, append(effects, more...)
}

// noteOutcome tells it behind the statement. A failure has its mark instead.
func noteOutcome(run Run) []Effect {
	if run.Place.Buffer == 0 || run.Status == Failed {
		return nil
	}
	text := outcome(run)
	if run.Status == Succeeded {
		text = "✓ " + text
	}
	if run.Took > 0 {
		text += "  " + grid.Duration(run.Took)
	}
	return []Effect{NoteOutcome{Place: run.Place, Statement: run.Statement, Text: text}}
}

// openStatement shows the result of the selected statement.
func openStatement(state State) (State, []Effect) {
	row := state.Batch.View.Row
	switch run := state.Batch.Runs[row]; {
	case state.Run.active():
		state.Notice = "Still running. ctrl+c cancels it."
		return state, nil
	case run.Status == NotRun:
		state.Notice = "This one did not run."
		return state, nil
	default:
		state.Run, state.Batch.At, state.Batch.Shown = run, row, false
	}
	return state, recount(state)
}

// closeStatement goes back to the overview.
func closeStatement(state State) State {
	state = keepRun(state)
	state.Batch.Shown = true
	return state
}

// countedInBatch keeps a total for the statement it belongs to.
func countedInBatch(state State, event RowsCounted) State {
	i := slices.IndexFunc(state.Batch.Runs, func(r Run) bool { return r.ID == event.Run })
	if i < 0 {
		return state
	}
	state.Batch.Runs = slices.Clone(state.Batch.Runs)
	state.Batch.Runs[i].Total = event.Rows
	return redrawStatement(state, i)
}

// drawOverview makes the table. The cursor stays where it is.
func drawOverview(state State) State {
	b := &state.Batch // our own copy
	b.View.Status, b.View.HideNull, b.View.Widest = Succeeded, true, widestStep
	b.View.Result = db.Result{Columns: overviewColumns, Rows: make([][]db.Value, len(b.Runs))}
	syntax := currentProfile(state).Syntax
	for i, run := range b.Runs {
		b.View.Result.Rows[i] = overviewRow(i, run, sqltext.OneLine(run.Statement, syntax))
		if run.Status == NotRun && state.Run.active() && inBatch(state) {
			b.View.Result.Rows[i][1].Text = "" // it may still
		}
	}
	b.View.Widths = grid.WidthsUpTo(b.View.Result, widestStep)
	return state
}

// redrawStatement is drawOverview for when only one row has changed. With many
// statements it is much faster.
func redrawStatement(state State, i int) State {
	view := &state.Batch.View // our own copy
	rows := slices.Clone(view.Result.Rows)
	rows[i] = overviewRow(i, state.Batch.Runs[i], rows[i][len(overviewColumns)-1].Text)
	view.Result.Rows = rows
	widths := grid.WidthsUpTo(db.Result{Columns: overviewColumns, Rows: rows[i : i+1]}, widestStep)
	for column, width := range view.Widths {
		widths[column] = max(widths[column], width)
	}
	view.Widths = widths
	return state
}

func overviewRow(i int, run Run, statement string) []db.Value {
	took := db.Value{Kind: db.Null}
	if run.Took > 0 {
		took = db.Value{Kind: db.Text, Text: grid.Duration(run.Took)}
	}
	return []db.Value{
		{Kind: db.Number, Text: strconv.Itoa(i + 1)},
		{Kind: db.Text, Text: ansi.Truncate(outcome(run), widestOutcome, "…")},
		took,
		{Kind: db.Text, Text: statement},
	}
}

// outcomeNames are for when there is no more to tell.
var outcomeNames = map[RunStatus]string{
	NotRun: "not run", Running: "running", Cancelling: "cancelling", Cancelled: "cancelled", Succeeded: "done",
}

// outcome says in a few words what came of a statement.
func outcome(run Run) string {
	switch {
	case run.Status == Failed:
		return "failed: " + grid.Clean(run.Problem)
	case run.Status == Succeeded && len(run.Result.Columns) > 0:
		return RowsOf(run)
	case run.Status == Succeeded && run.Result.Affected != db.Unknown:
		return grid.Count(int(run.Result.Affected), "row") + " affected"
	}
	return outcomeNames[run.Status]
}

// RowsOf says how many rows a result has, how many of them we read, and what we left out.
func RowsOf(run Run) string {
	rows := rowsRead(run)
	if run.Result.Others > 0 {
		rows += ", " + grid.Count(run.Result.Others, "more result") + " not shown"
	}
	return rows
}

func rowsRead(run Run) string {
	read := len(run.Result.Rows)
	switch {
	case run.Total > read:
		return "first " + grid.Digits(read) + " of " + grid.Count(run.Total, "row")
	case run.Result.Truncated:
		return "first " + grid.Count(read, "row")
	}
	return grid.Count(read, "row")
}
