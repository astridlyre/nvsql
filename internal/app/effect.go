package app

import (
	"time"

	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
)

// Effect describes work for the shell to do. Effects are plain data, so tests
// can compare them.
//
//sumtype:decl
type Effect interface{ isEffect() }

// Exit stops the program.
type Exit struct{}

// StartEditor starts Neovim with a screen of the given size.
type StartEditor struct{ Size Size }

// ResizeEditor changes the size of Neovim's screen.
type ResizeEditor struct{ Size Size }

// SendKeys types keys in Neovim, in its own notation.
type SendKeys struct{ Keys string }

// PasteText inserts text in Neovim literally.
type PasteText struct{ Text string }

// FindPassword looks up a stored password. The answer is PasswordFound or
// PasswordMissing.
type FindPassword struct {
	ID      int
	Profile string
}

// OpenConnection connects. The answer is ConnectionOpened or ConnectionRefused.
type OpenConnection struct {
	ID       int
	Profile  config.Profile
	Password db.Secret
}

// CheckConnection finds out whether a connection still works. It waits for
// nothing and disturbs no query. The answer is ConnectionChecked.
type CheckConnection struct {
	ID   int
	Runs int // the number of runs so far, for the answer
}

// Later sends an event after a while.
type Later struct {
	After time.Duration
	Event Event
}

// CloseConnection closes a connection, or gives up on opening it.
type CloseConnection struct{ ID int }

// OpenQueries shows a file with queries in Neovim, unless the user is busy with
// another file.
type OpenQueries struct{ Path, Adapter string }

// RunQuery runs a statement. The answer is QueryFinished or QueryFailed.
type RunQuery struct {
	ID         int
	Connection int
	Statement  string
	Limit      db.Limit
	Guarded    bool // the user didn't write it, so it must not cost them their transaction
}

// CancelQuery stops a query. RunQuery still gives its answer.
type CancelQuery struct{ ID int }

// LoadSchema asks what the database contains. The answer is SchemaLoaded or
// SchemaFailed, or nothing if the adapter can't tell.
type LoadSchema struct{ Connection int }

// Inspect asks about one thing in the database. The answer is Inspected or
// InspectionFailed.
type Inspect struct {
	ID         int
	Connection int
	Object     db.Object
	Aspect     Aspect
}

// Remember adds to the history of a connection. The shell fills in the time, and
// a name for a group, which is a number of this session or 0.
type Remember struct {
	Path    string
	Group   int
	Entries []Entry
}

// LoadHistory answers with HistoryLoaded.
type LoadHistory struct {
	ID   int
	Path string
}

// LoadRecent answers with RecentLoaded.
type LoadRecent struct {
	Connection int
	Path       string // of the history
}

// LoadQueries answers with QueriesLoaded: those in a folder.
type LoadQueries struct {
	ID     int
	Folder string
}

// SaveQuery writes a query to a file, and answers with QuerySaved.
type SaveQuery struct {
	Path, Name, Text string
	Replace          bool // there may be one already
}

// DeleteQuery answers with QueryDeleted.
type DeleteQuery struct{ Path, Name string }

// PutText adds text at the end of what the user is editing, or of the queries if
// that can't be changed.
type PutText struct {
	Path, Adapter string // of the queries
	Text          string
}

// NoteOutcome shows in Neovim, behind a statement, what came of it, if the
// statement is still at its place.
type NoteOutcome struct {
	Place     Place
	Statement string
	Text      string
}

// MarkMistake shows in Neovim what is wrong with a statement, if that is still
// there. Start and End are offsets into it; if they are the same, only the line is
// known.
type MarkMistake struct {
	Place      Place
	Statement  string
	Start, End int
	Message    string
}

// ShowDefinition shows a statement in a tab of its own in Neovim.
type ShowDefinition struct{ Name, Text string }

// OfferCompletions answers CompletionRequested.
type OfferCompletions struct {
	ID          int
	Completions complete.Completions
}

// OfferDescription answers DescriptionRequested. The text is empty if there is
// nothing to tell.
type OfferDescription struct {
	ID   int
	Text string
}

// Copy puts text on the clipboard. The answer is Copied or CopyFailed.
type Copy struct {
	What string // for the message about it
	Text string
	Rest string // what to say about rows that aren't in it, if there are any
}

// Explain asks how the database would carry out a statement. The answer is
// Explained or ExplainFailed.
type Explain struct {
	ID         int
	Connection int
	Statement  string
	Measure    bool // run it, and tell how that went
}

// CancelExplain stops that. The answer is still ExplainFailed, or Explained if
// it was too late.
type CancelExplain struct{ ID int }

// Trace asks which tables the columns of a result are from. The answer is Traced
// or TraceFailed.
type Trace struct {
	ID         int
	Connection int
	Statement  string
	Columns    int
}

// CancelTrace stops that. The answer still comes.
type CancelTrace struct{ ID int }

// CountRows counts the rows of a result that wasn't read to its end. It gives way
// to anything else in the session. The answer is RowsCounted, or nothing if it
// can't tell in time.
type CountRows struct {
	Run        int
	Connection int
	Statement  string
	Columns    int
	Within     time.Duration
}

// ListFolders asks what folders there are in one. The answer is FoldersListed.
// Paths in effects are as the user typed them.
type ListFolders struct {
	ID   int
	Path string
}

// CheckFile asks whether a file can be written. The answer is FileChecked.
type CheckFile struct {
	ID      int
	Path    string
	Private bool // it is for our own folder, which may not be there yet
}

// Export writes rows to a file: those the statement gives, or the result if
// there is no statement. The answer is ExportFinished or ExportFailed.
type Export struct {
	ID         int
	Path       string
	Replace    bool // another file may have that name
	Format     export.Format
	Connection int
	Statement  string
	Result     db.Result
}

// CancelExport stops an export. Export still gives its answer.
type CancelExport struct{ ID int }

// Tick asks for a Ticked after a while.
type Tick struct{ After time.Duration }

func (CountRows) isEffect()        {}
func (ListFolders) isEffect()      {}
func (CheckFile) isEffect()        {}
func (Export) isEffect()           {}
func (CancelExport) isEffect()     {}
func (CheckConnection) isEffect()  {}
func (Later) isEffect()            {}
func (Tick) isEffect()             {}
func (Copy) isEffect()             {}
func (LoadSchema) isEffect()       {}
func (ShowDefinition) isEffect()   {}
func (MarkMistake) isEffect()      {}
func (NoteOutcome) isEffect()      {}
func (Remember) isEffect()         {}
func (LoadHistory) isEffect()      {}
func (LoadRecent) isEffect()       {}
func (LoadQueries) isEffect()      {}
func (SaveQuery) isEffect()        {}
func (DeleteQuery) isEffect()      {}
func (PutText) isEffect()          {}
func (Inspect) isEffect()          {}
func (Explain) isEffect()          {}
func (CancelExplain) isEffect()    {}
func (Trace) isEffect()            {}
func (CancelTrace) isEffect()      {}
func (OfferCompletions) isEffect() {}
func (OfferDescription) isEffect() {}
func (OpenQueries) isEffect()      {}
func (RunQuery) isEffect()         {}
func (CancelQuery) isEffect()      {}
func (Exit) isEffect()             {}
func (StartEditor) isEffect()      {}
func (ResizeEditor) isEffect()     {}
func (SendKeys) isEffect()         {}
func (PasteText) isEffect()        {}
func (FindPassword) isEffect()     {}
func (OpenConnection) isEffect()   {}
func (CloseConnection) isEffect()  {}
