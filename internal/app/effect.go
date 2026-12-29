package app

import (
	"time"

	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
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

// CloseConnection closes a connection, or gives up on opening it.
type CloseConnection struct{ ID int }

// OpenQueries shows a file with queries in Neovim, unless the user is busy with
// another file.
type OpenQueries struct{ Path string }

// RunQuery runs a statement. The answer is QueryFinished or QueryFailed.
type RunQuery struct {
	ID         int
	Connection int
	Statement  string
	Limit      db.Limit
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

// ShowDefinition shows a statement in a tab of its own in Neovim.
type ShowDefinition struct{ Name, Text string }

// OfferCompletions answers CompletionRequested.
type OfferCompletions struct {
	ID          int
	Completions complete.Completions
}

// Copy puts text on the clipboard. The answer is Copied or CopyFailed.
type Copy struct {
	What string // for the message about it
	Text string
}

// Tick asks for a Ticked after a while.
type Tick struct{ After time.Duration }

func (Tick) isEffect()             {}
func (Copy) isEffect()             {}
func (LoadSchema) isEffect()       {}
func (ShowDefinition) isEffect()   {}
func (Inspect) isEffect()          {}
func (OfferCompletions) isEffect() {}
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
