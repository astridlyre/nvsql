package app

import (
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/sqltext"
)

// Entry is a statement that ran, as the history keeps it.
type Entry struct {
	When      time.Time // it started
	Statement string    // empty if it was left out
	LeftOut   string    // why
	Outcome   string
	Took      time.Duration
	Database  string // the current one
	Batch     string // the same for all that ran together; empty for one alone
}

const (
	// longestKept is the most of a statement that the history keeps, in bytes.
	// Half a statement would be worse than none.
	longestKept = 64 << 10
	// longestOutcome is the most of a message that it keeps, in cells.
	longestOutcome = 300
	// widestPast leaves room for the outcome next to a long statement, in cells.
	widestPast = 60
)

// historyColumns are those of the list. The first ties together what ran
// together. The statement comes early, because that is what one looks for.
var historyColumns = []string{"", "when", "statement", "outcome", "time", "database"}

// remember adds what the user ran to the history once it is over, however that
// came about. It compares the states before and after an event, so that no way
// for a statement to end can be forgotten.
func remember(before, state State, exiting bool) []Effect {
	run := before.Run
	if !run.active() || run.Title != "" || !currentProfile(before).History || before.HistoryDir == "" {
		return nil
	}
	batch, at := before.Batch.Runs, before.Batch.At
	together := inBatch(before)
	now := run
	switch {
	case state.Run.ID == run.ID:
		now = state.Run
	case together && inBatch(state) && state.Batch.Runs[at].ID == run.ID:
		now = state.Batch.Runs[at]
	default:
		now.Status = Cancelled
	}
	if now.active() {
		if !exiting {
			return nil
		}
		now.Status = Cancelled // the session ends with us
	}

	effect := Remember{Path: historyPath(before), Entries: []Entry{entryOf(before, now)}}
	if together {
		effect.Group = batch[0].ID
		if exiting || !state.Run.active() { // it stopped here, but the block should come back whole
			for _, rest := range batch[at+1:] {
				effect.Entries = append(effect.Entries, entryOf(before, rest))
			}
		}
	}
	return []Effect{effect}
}

func entryOf(state State, run Run) Entry {
	entry := Entry{Statement: run.Statement, Outcome: ansi.Truncate(outcome(run), longestOutcome, "…"), Took: run.Took, Database: state.Schema.Current}
	switch {
	case sqltext.Secret(run.Statement, currentProfile(state).Syntax):
		entry.LeftOut = "may contain a password"
	case len(run.Statement) > longestKept:
		entry.LeftOut = "too long"
	default:
		return entry
	}
	entry.Statement = ""
	if run.Status == Failed { // the message may quote it
		entry.Outcome = "failed"
	}
	return entry
}

// fileFor is where something is kept for the current connection.
func fileFor(state State, dir, ending string) string {
	return filepath.Join(dir, url.PathEscape(currentProfile(state).Name)+ending) // a name may contain slashes
}

func historyPath(state State) string { return fileFor(state, state.HistoryDir, ".jsonl") }

// openHistory shows what ran on this connection, in place of the results.
func openHistory(state State) (State, []Effect) {
	switch {
	case Asking(state) || state.Saving.Open:
		return state, nil
	case !state.Connection.familiar():
		state.Notice = "Not connected. Choose a connection in the sidebar."
		return state, nil
	case !currentProfile(state).History || state.HistoryDir == "":
		state.Notice = "The history of this connection is turned off."
		return state, nil
	}
	from, hid := state.Focus, state.ResultsHidden
	if state.Detail.Open { // that goes, so esc leads back to where it came from
		from, hid = state.Detail.From, state.Detail.Hid
	}
	state, effects := stopPlanning(state)
	state.Asked = Question{ID: state.Asked.ID + 1, Answered: true} // nothing about a table
	state.Detail = Detail{Open: true, History: true, Title: "history", From: from, Hid: hid, Run: Run{ID: state.Asked.ID, Status: Running}}
	state.ResultsHidden = false
	return focus(state, Results), append(effects, LoadHistory{ID: state.Asked.ID, Path: historyPath(state)})
}

func historyLoaded(state State, event HistoryLoaded) State {
	run := &state.Detail.Run // our own copy
	if !state.Detail.Open || !state.Detail.History || run.ID != event.ID {
		return state
	}
	if event.Problem != "" {
		run.Status, run.Problem = Failed, event.Problem
		return state
	}
	state.Detail.Entries = event.Entries
	run.Status, run.Result = Succeeded, historyTable(event.Entries, event.Now, currentProfile(state).Syntax)
	run.HideNull, run.Widest, run.Row = true, widestPast, max(len(event.Entries)-1, 0)
	run.Widths = grid.WidthsUpTo(run.Result, widestPast)
	return state
}

func historyTable(entries []Entry, now time.Time, syntax sqltext.Syntax) db.Result {
	text := func(text string) db.Value {
		if text == "" {
			return db.Value{Kind: db.Null}
		}
		return db.Value{Kind: db.Text, Text: text}
	}
	result := db.Result{Columns: historyColumns, Rows: make([][]db.Value, len(entries))}
	for i, entry := range entries {
		took, statement := "", "left out, "+entry.LeftOut
		if entry.Took > 0 {
			took = grid.Duration(entry.Took)
		}
		if entry.LeftOut == "" {
			statement = sqltext.OneLine(entry.Statement, syntax)
		}
		result.Rows[i] = []db.Value{
			{Kind: db.Text, Text: bracket(entries, i)}, text(moment(entry.When, now)), text(statement), text(ansi.Truncate(entry.Outcome, widestOutcome, "…")),
			text(took), text(entry.Database),
		}
	}
	return result
}

// moment leaves out the date of today.
func moment(when, now time.Time) string {
	when = when.In(now.Location())
	if when.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return when.Format(time.TimeOnly)
	}
	return when.Format("2006-01-02 15:04")
}

// brackets are drawn by whether the entries above and below ran together with
// this one.
var brackets = map[[2]bool]string{
	{false, false}: "╶", {false, true}: "┌", {true, true}: "│", {true, false}: "└",
}

func bracket(entries []Entry, i int) string {
	batch := entries[i].Batch
	if batch == "" {
		return ""
	}
	return brackets[[2]bool{i > 0 && entries[i-1].Batch == batch, i+1 < len(entries) && entries[i+1].Batch == batch}]
}

// putEntry puts the selected statement where the user writes, or all that ran
// together with it. It never runs anything.
func putEntry(state State, block bool) (State, []Effect) {
	if !state.Detail.History || len(state.Detail.Entries) == 0 {
		return state, nil
	}
	selected := state.Detail.Entries[state.Detail.Run.Row]
	entries := []Entry{selected}
	if block && selected.Batch != "" {
		entries = slices.DeleteFunc(slices.Clone(state.Detail.Entries), func(e Entry) bool { return e.Batch != selected.Batch })
	}
	switch {
	case !slices.ContainsFunc(entries, func(e Entry) bool { return e.LeftOut == "" }):
		state.Notice = "This was left out of the history: " + selected.LeftOut + "."
		return state, nil
	case state.Editor.Status != EditorRunning:
		state.Notice = "Neovim is not running, so it can't take this."
		return state, nil
	}
	var text strings.Builder
	for _, entry := range entries {
		if entry.LeftOut != "" {
			text.WriteString("-- left out, " + entry.LeftOut + "\n")
			continue
		}
		text.WriteString(entry.Statement + ";\n")
	}
	state = focus(closeHistory(state), Query)
	return state, []Effect{PutText{Path: queriesPath(state), Adapter: currentProfile(state).Adapter, Text: text.String()}}
}

// closeHistory goes back to where the user was, unless they have moved on.
func closeHistory(state State) State {
	state.Detail.Open = false
	to := state.Detail.From
	if state.Run.Status == NotRun || state.Detail.Hid {
		if to == Results { // that goes out of sight
			to = Query
		}
		return hideResults(state, to)
	}
	if state.Focus == Results {
		return focus(state, to)
	}
	return state
}
