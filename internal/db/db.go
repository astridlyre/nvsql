// Package db says what nvsql needs from a database, without assuming how any
// particular one behaves. Adapters live in their own packages.
package db

import (
	"context"
	"errors"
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
	// Close may be called more than once.
	Close() error
}

// ErrPasswordRejected means that another password might work.
var ErrPasswordRejected = errors.New("password rejected")

// Description is what the rest of nvsql knows about an adapter.
type Description struct {
	Name     string // as written in the config file
	Fields   []Field
	Password bool // whether connecting takes a password
}

// Field is one setting of a connection.
type Field struct {
	Name     string
	Default  string
	Required bool
	Number   bool     // only whole numbers are valid
	Choices  []string // if set, only these are valid
}

// Target is where to connect to. Fields holds a value for every field the
// adapter describes; it is empty for optional ones left out.
type Target struct {
	Fields   map[string]string
	Password Secret
}
