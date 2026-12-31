// Package db says what nvsql needs from a database, without assuming how any
// particular one behaves. Adapters live in their own packages.
package db

import (
	"context"
	"errors"
	"slices"

	"flat9.dev/nvsql/internal/sqltext"
)

// Adapter connects to one kind of database.
type Adapter interface {
	Describe() Description
	// Open returns a session that is ready for use. The context covers the
	// opening only, not the session. A password the server refuses is reported
	// as ErrPasswordRejected.
	Open(ctx context.Context, target Target) (Session, error)
}

// Session is one conversation with a database: whatever a statement sets up,
// the next one finds.
type Session interface {
	Ping(ctx context.Context) error
	// Run runs exactly one statement, once. It reads rows up to the limit and
	// leaves the rest, without waiting for them.
	//
	// Cancelling ctx stops the statement but keeps the session, and gives an
	// error that is ctx.Err(). A change that was complete by then is reported
	// as a success. ErrSessionLost means that the session is of no more use, and
	// ErrTransactionUndone that all work since the transaction began is gone.
	Run(ctx context.Context, statement string, limit Limit) (Result, error)
	// Close may be called more than once.
	Close() error
}

// Lister is a Session that can say what the database contains. It is optional.
type Lister interface {
	// Schema may run at the same time as Run, and doesn't wait for it.
	Schema(ctx context.Context) (Schema, error)
}

// Inspector is a Session that can say more about one thing in a Schema. It is
// optional. Like Schema, its methods don't wait for a running query.
type Inspector interface {
	// About tells what belongs to a table or view.
	About(ctx context.Context, table Object) (About, error)
	// Definition returns the statement that creates it.
	Definition(ctx context.Context, object Object) (string, error)
}

// About is what belongs to a table besides its columns.
type About struct {
	Indexes    []Index
	RefersTo   []Reference // its foreign keys
	ReferredBy []Reference // those of others, or its own, that lead to it
	Triggers   []TableTrigger
}

// Index is a way to find rows quickly.
type Index struct {
	Name    string
	Columns []string // or expressions, in order
	Details []string // in words, such as "unique"
}

// Reference is a foreign key.
type Reference struct {
	Name     string   // may be empty
	Other    Object   // the table at the other end, whichever that is
	From, To []string // the columns that refer, and those they refer to, in pairs
	Details  []string // only what is unusual, such as "on delete cascade"
}

// Complete says whether we know every column at both ends.
func (r Reference) Complete() bool {
	return len(r.From) > 0 && len(r.From) == len(r.To) && !slices.Contains(r.To, "")
}

// TableTrigger runs when rows of a table change.
type TableTrigger struct {
	Object Object
	When   string // such as "before insert"
}

// Explainer is a Session that can say how it would carry out a statement. It is
// optional.
type Explainer interface {
	// Explain needs the session to itself, like Run, and can be stopped like it.
	// It changes nothing, but a database may work out parts of the statement
	// while it plans, so it can take a while.
	Explain(ctx context.Context, statement string) ([]Step, error)
}

// Step is a part of a plan. It gets its rows from the steps right below it that
// are one deeper.
type Step struct {
	Depth int
	Text  string
	Does  []Work
	// Rows and Cost are estimates, for one time that the step is carried out.
	// They are numbers, or null if the database doesn't tell.
	Rows, Cost Value
	// Read is how many rows it looks at to find those, if the database tells that apart.
	Read Value
	// Measured has what really happened, if the statement ran.
	Measured Measured
}

// Work is something in a step that can take long.
type Work string

const (
	ReadsTable Work = "reads table" // all of it, without an index
	ReadsIndex Work = "reads index" // all of it
	Sorts      Work = "sorts"
	Stores     Work = "stores" // rows in a temporary table
	// StopsEarly is the opposite: the steps below need not give all their rows.
	StopsEarly Work = "stops early"
	// FindsFirst is the same, but the first step below still gives all.
	FindsFirst Work = "finds first"
	// Gathers needs all rows from below before it gives any, like Sorts and
	// Stores, but is not worth a note.
	Gathers Work = "gathers"
	// Shares means that its loops are processes that each do a part.
	Shares Work = "shares"
	// Rereads means that the second step below may give the same rows several times, and
	// counts them each time.
	Rereads Work = "rereads"
)

// Measured is how a step went. All are numbers, or null if there is nothing to
// tell.
type Measured struct {
	Rows   Value // each time, on average
	Read   Value // the same for Step.Read
	Loops  Value // how often it was carried out; 0 if never
	Millis Value // the time for all loops, with that of the steps below
}

// Measurer is a Session that can run a statement and say how each step went. It
// is optional.
type Measurer interface {
	// Measure is like Explain, but does run the statement, and drops the result.
	// It refuses statements that may change something.
	Measure(ctx context.Context, statement string) ([]Step, error)
}

// Tracer is a Session that can say where the columns of a result are from. It is
// optional.
type Tracer interface {
	// Trace gives an Origin for each column of the rows that a statement gives, of
	// which there are that many. An Origin that isn't certain is left empty.
	//
	// Like Explain, it needs the session to itself and can be stopped, and a
	// database may work out parts of the statement for it. So it is only for one
	// that does no harm when it runs again.
	Trace(ctx context.Context, statement string, columns int) ([]Origin, error)
}

// Origin is the column of a table that the values in a column of a result were
// taken from, unchanged, or of a view if that is as far as one can tell. It is
// empty if they were worked out, or if that isn't certain.
type Origin struct {
	Namespace, Table, Column string
	// Source is the same for all columns that are from the same row of the table,
	// which may be in a statement more than once. Empty if that isn't certain.
	Source string
}

// Transaction is one that ending the session would roll back, however it began.
type Transaction string

const (
	UnknownTransaction Transaction = "" // nobody could tell
	NoTransaction      Transaction = "none"
	OpenTransaction    Transaction = "open"
	FailedTransaction  Transaction = "failed" // the database refuses everything until a rollback
)

// Unverified is a Session that knows whether somebody else could pretend to be the server.
// It is optional.
type Unverified interface {
	Unverified() bool
}

// Transactor is a Session that knows about its transaction. It is optional.
type Transactor interface {
	// Transaction needs the session to itself, like Run.
	Transaction(ctx context.Context) (Transaction, error)
}

// Guard is a Session where an error or a cancel fails the transaction. It is
// optional.
type Guard interface {
	// Guard does some work in the session, such as a Run. Whatever becomes of it,
	// a transaction is as open afterwards as it was before.
	Guard(ctx context.Context, work func() error) error
}

// Guarded does what the user didn't write, so that it can't cost them their
// transaction. Methods of a session such as Count see to that by themselves.
func Guarded(ctx context.Context, session Session, work func() error) error {
	if guard, ok := session.(Guard); ok {
		return guard.Guard(ctx, work)
	}
	return work()
}

// Streamer is a Session that can hand over a result of any size. It is
// optional.
type Streamer interface {
	// Stream runs a statement like Run, but passes on every row and keeps none.
	// An error from the sink stops the statement, keeps the session, and is
	// returned.
	Stream(ctx context.Context, statement string, sink Sink) error
}

// Sink takes a result piece by piece: the columns once, then each row.
type Sink struct {
	Columns func(names []string) error
	Row     func(values []Value) error
	// Another is called for each further result of the statement, whose rows we leave
	// out. It may be nil.
	Another func()
}

// Counter is a Session that can count the rows of a result without fetching
// them. It is optional.
type Counter interface {
	// Count runs in the session, so it sees what Run would see. The statement
	// gives rows with that many columns. An error may only mean that this kind
	// of statement can't be counted. Cancelling works as it does for Run.
	Count(ctx context.Context, statement string, columns int) (int, error)
}

// Schema is what a database contains, as far as names go.
type Schema struct {
	Current string // the namespace that names without one belong to
	Others  string // a heading for the other namespaces, if there can be any
	Tables  []Table
	Objects []Object // what there is besides tables and views
	Partial bool     // there is more, but too much to load
}

// ObjectKind is the kind of a thing with a name and a definition. It reads as
// the word that follows "create".
type ObjectKind string

const (
	BaseTable ObjectKind = "table"
	View      ObjectKind = "view"
	// MaterializedView keeps its rows, and can have indexes.
	MaterializedView ObjectKind = "materialized view"
	Function         ObjectKind = "function"
	Procedure        ObjectKind = "procedure"
	Event            ObjectKind = "event"
	Trigger          ObjectKind = "trigger"
)

// Object names one thing in a namespace.
type Object struct {
	Namespace string
	Kind      ObjectKind
	Name      string // of a routine, with the types of its arguments if others can share the name
	Of        string // the table of a trigger, if others can share the name
}

// Table is anything with rows that a query can name.
type Table struct {
	Namespace string // the database or schema it is in
	Name      string
	View      bool
	Stored    bool // a view that keeps its rows
	Columns   []Column
	RefersTo  []Reference // its foreign keys
}

// Object names the table without its columns.
func (t Table) Object() Object {
	kind := BaseTable
	if t.View {
		kind = View
	}
	if t.View && t.Stored {
		kind = MaterializedView
	}
	return Object{Namespace: t.Namespace, Kind: kind, Name: t.Name}
}

// Column is a column of a table.
type Column struct {
	Name   string
	Type   string // as the database writes it
	Filled bool   // by the database itself, when a row is added
}

// MistakeError is an error that tells what is wrong with a statement. Run,
// Explain and Measure may return one.
type MistakeError struct {
	Err     error
	Mistake sqltext.Mistake // in the statement as it was given
}

func (e *MistakeError) Error() string { return e.Err.Error() }

func (e *MistakeError) Unwrap() error { return e.Err }

// ErrPasswordRejected means that another password might work.
var ErrPasswordRejected = errors.New("password rejected")

// ErrPasswordExposed means that we didn't send the password, because others could have
// read it on the way.
var ErrPasswordExposed = errors.New(`the password wasn't sent: the server wants it readable, and this connection isn't encrypted (see "tls")`)

// ErrTransactionUndone comes with another error, and means that the database has rolled
// back the whole transaction because of it, not only the statement.
var ErrTransactionUndone = errors.New("the whole transaction was rolled back")

// ErrSessionLost means that only a new session can help.
var ErrSessionLost = errors.New("connection lost")

// Limit says when to stop reading rows, whichever comes first.
type Limit struct{ Rows, Bytes int }

// Result is what a statement gave.
type Result struct {
	Columns   []string // none if the statement returns no rows
	Rows      [][]Value
	Truncated bool  // there were more rows
	Affected  int64 // rows changed, or Unknown
	Others    int   // how many more results there were, which we leave out
}

// Unknown stands for a number of rows the database doesn't tell.
const Unknown = -1

// Kind is the sort of value, as far as showing it is concerned.
type Kind uint8

const (
	Null   Kind = iota
	Text        // also dates, JSON and whatever else reads as text
	Number      // written out in full, so that no digit gets lost
	Binary      // the raw bytes
)

// Value is one field of a row.
type Value struct {
	Kind Kind
	Text string
}

// Description is what the rest of nvsql knows about an adapter.
type Description struct {
	Name     string // as written in the config file
	Fields   []Field
	Password bool // whether connecting takes a password
	// Host and Port name the fields with the address, if it is reached over the
	// network.
	Host, Port string
	Syntax     sqltext.Syntax
}

// Field is one setting of a connection.
type Field struct {
	Name     string
	Default  string
	Required bool
	Number   bool     // only whole numbers are valid
	Choices  []string // if set, only these are valid
	// Needs names another field, and the value without which this one means nothing.
	Needs [2]string
}

// Target is where to connect to. Fields holds a value for every field the
// adapter describes; it is empty for optional ones left out.
type Target struct {
	Fields   map[string]string
	Password Secret
}
