package app

import (
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/screen"
	"flat9.dev/nvsql/internal/sqltext"
)

// Event describes something that happened.
//
//sumtype:decl
type Event interface{ isEvent() }

// Resized reports the terminal size in cells.
type Resized struct{ Width, Height int }

// KeyPressed reports a key, named as Bubble Tea names it. Text is what it
// types, if anything.
type KeyPressed struct{ Key, Text string }

// Pasted reports text pasted into the terminal.
type Pasted struct{ Text string }

// EditorRedrew reports a new frame from Neovim.
type EditorRedrew struct{ Changes []screen.Change }

// EditorSplitsChanged reports which directions lead to another Neovim split.
type EditorSplitsChanged struct{ Directions []string }

// EditorColorsChanged reports whether Neovim wants palette colours or its exact
// ones.
type EditorColorsChanged struct{ Palette bool }

// EditorExited reports that Neovim ended. Problem is empty after a normal quit.
type EditorExited struct{ Problem string }

// PasswordFound reports the stored password for a connection attempt.
type PasswordFound struct {
	ID       int
	Password db.Secret
}

// PasswordMissing reports that none could be read. Problem is empty if there
// simply is none.
type PasswordMissing struct {
	ID      int
	Problem string
}

// ConnectionOpened reports that a connection attempt succeeded.
type ConnectionOpened struct {
	ID         int
	Unverified bool // somebody else could pretend to be the server
}

// ConnectionRefused reports that a connection attempt failed.
type ConnectionRefused struct {
	ID               int
	Problem          string
	PasswordRejected bool // another password might work
	PasswordExposed  bool // it wasn't even sent, so nobody knows whether it is right
}

// CheckDue reports that it is time to check an idle connection.
type CheckDue struct{ ID int }

// ConnectionChecked answers CheckConnection. Problem is empty if it works.
type ConnectionChecked struct {
	ID          int
	Runs        int // from CheckConnection
	Problem     string
	Transaction db.Transaction
}

// SetupReady reports that the command behind a connection has done what the
// connection needs, which comes next.
type SetupReady struct{ ID int }

// SetupEnded reports that the command behind a connection has ended. That may
// have been its job, or the end of the connection.
type SetupEnded struct{ ID int }

// RetryDue reports that it is time to connect again.
type RetryDue struct{ ID int }

// QueryRequested reports that the user wants to run something in the editor.
type QueryRequested struct {
	Text     string
	Cursor   int     // byte offset in Text
	Selected bool    // Text is a selection, to be run as it is
	For      Purpose // only ToRun runs it as it is
	Place    Place   // of Text
	Queries  string  // the file of queries the editor had then, or "" for none
}

// Place is where a text starts in the editor.
type Place struct {
	Buffer int // 0 if it can't be told
	At     int // byte offset
}

// Purpose is what to do with a statement.
type Purpose string

const (
	ToRun     Purpose = "run"
	ToExplain Purpose = "explain" // show how it would run
	ToMeasure Purpose = "measure" // run it, and show how that went
)

// Explained answers Explain.
type Explained struct {
	ID    int
	Steps []db.Step
	Took  time.Duration
}

// ExplainFailed reports that there is no plan.
type ExplainFailed struct {
	ID             int
	Problem        string
	Mistake        sqltext.Mistake
	Cancelled      bool
	ConnectionLost bool
}

// Traced answers Trace, with an origin for each column.
type Traced struct {
	ID      int
	Origins []db.Origin
}

// TraceFailed reports that we can't tell where the columns are from.
type TraceFailed struct {
	ID             int
	Problem        string
	Cancelled      bool
	ConnectionLost bool
}

// QueryFinished reports the result of a query.
type QueryFinished struct {
	ID          int
	Result      db.Result
	Took        time.Duration
	Transaction db.Transaction
}

// QueryFailed reports that a query gave no result.
type QueryFailed struct {
	ID             int
	Problem        string
	Mistake        sqltext.Mistake
	Took           time.Duration
	Cancelled      bool
	ConnectionLost bool
	Transaction    db.Transaction
	Undone         bool // the transaction, with all that was done in it
}

// ListRequested reports that the user wants to see a list.
type ListRequested struct{ List List }

// SaveRequested reports that the user wants to keep a statement, or what they
// selected, under a name. Without a name we ask for one.
type SaveRequested struct {
	Text     string
	Cursor   int // byte offset
	Selected bool
	Name     string
	Queries  string // as in QueryRequested
}

// QueriesLoaded answers LoadQueries.
type QueriesLoaded struct {
	ID      int
	Now     time.Time
	Queries []SavedQuery
	Problem string
}

// QuerySaved answers SaveQuery.
type QuerySaved struct{ Name, Problem string }

// QueryDeleted answers DeleteQuery.
type QueryDeleted struct{ Name, Problem string }

// HistoryLoaded answers LoadHistory. Now is when, for the times.
type HistoryLoaded struct {
	ID      int
	Now     time.Time
	Entries []Entry
	Problem string
}

// RecentLoaded tells what ran on a connection in earlier sessions, oldest first.
type RecentLoaded struct {
	Connection int
	Entries    []Entry
}

// NotRemembered reports that the history can't be written.
type NotRemembered struct{ Problem string }

// SchemaLoaded reports what the database of a connection contains.
type SchemaLoaded struct {
	Connection int
	Schema     db.Schema
}

// EditorSilent reports that Neovim hasn't answered for a while. It is stuck in a loop, or
// waits for some program.
type EditorSilent struct{}

// EditorAnswered reports that it answers after all.
type EditorAnswered struct{}

// Terminated reports that nvsql has to end now, whatever is going on. Nobody can answer a
// question any more, because the terminal is gone.
type Terminated struct{}

// EditorReading reports whether Neovim is in the tab with a definition.
type EditorReading struct{ Reading bool }

// DefinitionClosed reports that the user closed the tab with a definition.
type DefinitionClosed struct{}

// SchemaFailed reports that the names could not be loaded.
type SchemaFailed struct {
	Connection int
	Problem    string
}

// Inspected answers Inspect, with either facts or a text.
type Inspected struct {
	ID    int
	About db.About
	Text  string
}

// InspectionFailed reports that there is no answer to Inspect.
type InspectionFailed struct {
	ID      int
	Problem string
}

// CompletionRequested reports that Neovim wants suggestions.
type CompletionRequested struct {
	ID     int
	Text   string
	Cursor int // byte offset in Text
}

// DescriptionRequested reports that Neovim wants to know about the name under
// the cursor.
type DescriptionRequested struct {
	ID     int
	Text   string
	Cursor int // byte offset in Text
}

// Copied reports that text is on the clipboard. Unsure means that the terminal
// was asked to do it, which never says whether it did.
type Copied struct {
	What   string
	Rest   string // as in Copy
	Unsure bool
}

// CopyFailed reports that the clipboard is as it was.
type CopyFailed struct{ Problem string }

// RowsCounted reports how many rows a query has in all.
type RowsCounted struct{ Run, Rows int }

// FoldersListed answers ListFolders. Problem is empty if it worked.
type FoldersListed struct {
	ID      int
	Names   []string
	Problem string
}

// FileChecked answers CheckFile. Problem is empty if the file can be written.
type FileChecked struct {
	ID      int
	Exists  bool
	Problem string
}

// ExportFinished reports that the file is complete. Path is its full path.
type ExportFinished struct {
	ID   int
	Rows int
	Path string
}

// ExportFailed reports that there is no new file.
type ExportFailed struct {
	ID             int
	Problem        string
	Cancelled      bool
	ConnectionLost bool
}

// Ticked reports that the time of a Tick is over, and how many rows an export has
// written by then.
type Ticked struct{ Export, Rows int }

func (RowsCounted) isEvent()          {}
func (FoldersListed) isEvent()        {}
func (FileChecked) isEvent()          {}
func (ExportFinished) isEvent()       {}
func (ExportFailed) isEvent()         {}
func (CheckDue) isEvent()             {}
func (ConnectionChecked) isEvent()    {}
func (SetupReady) isEvent()           {}
func (SetupEnded) isEvent()           {}
func (RetryDue) isEvent()             {}
func (Ticked) isEvent()               {}
func (Copied) isEvent()               {}
func (CopyFailed) isEvent()           {}
func (ListRequested) isEvent()        {}
func (SaveRequested) isEvent()        {}
func (QueriesLoaded) isEvent()        {}
func (QuerySaved) isEvent()           {}
func (QueryDeleted) isEvent()         {}
func (HistoryLoaded) isEvent()        {}
func (RecentLoaded) isEvent()         {}
func (NotRemembered) isEvent()        {}
func (SchemaLoaded) isEvent()         {}
func (EditorReading) isEvent()        {}
func (EditorSilent) isEvent()         {}
func (EditorAnswered) isEvent()       {}
func (Terminated) isEvent()           {}
func (DefinitionClosed) isEvent()     {}
func (SchemaFailed) isEvent()         {}
func (Inspected) isEvent()            {}
func (Explained) isEvent()            {}
func (ExplainFailed) isEvent()        {}
func (Traced) isEvent()               {}
func (TraceFailed) isEvent()          {}
func (InspectionFailed) isEvent()     {}
func (CompletionRequested) isEvent()  {}
func (DescriptionRequested) isEvent() {}
func (QueryRequested) isEvent()       {}
func (QueryFinished) isEvent()        {}
func (QueryFailed) isEvent()          {}
func (Resized) isEvent()              {}
func (KeyPressed) isEvent()           {}
func (Pasted) isEvent()               {}
func (EditorRedrew) isEvent()         {}
func (EditorSplitsChanged) isEvent()  {}
func (EditorColorsChanged) isEvent()  {}
func (EditorExited) isEvent()         {}
func (PasswordFound) isEvent()        {}
func (PasswordMissing) isEvent()      {}
func (ConnectionOpened) isEvent()     {}
func (ConnectionRefused) isEvent()    {}
