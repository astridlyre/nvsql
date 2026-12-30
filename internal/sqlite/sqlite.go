// Package sqlite opens SQLite files with nvsql. It uses SQLite directly rather
// than through database/sql, whose drivers turn text in date columns into
// timestamps.
package sqlite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var syntax = sqltext.Syntax{
	Quotes:       []sqltext.Quote{{Open: '\'', Close: '\''}, {Open: '"', Close: '"', Names: true}, {Open: '`', Close: '`', Names: true}, {Open: '[', Close: ']', Names: true}},
	LineComments: []sqltext.LineComment{{Start: "--"}},
	Compound:     []string{"trigger"},
	Keywords:     keywords,
	Functions:    functions,
	Familiar:     familiar,
	Phrases:      phrases,
	Snippets:     snippets,
	Reshaping:    reshaping,
	Reading:      reading,
	Secret:       []string{"password", "passwd", "pwd", "secret"},
	Browse:       "select * from <table>",
	Bytes:        "x'<hex>'",
	Explained:    explained,
}

// counted are the statements that set the number of changed rows.
var counted = []string{"insert", "update", "delete", "replace"}

// Adapter implements db.Adapter for SQLite 3.
type Adapter struct{}

// Describe implements db.Adapter.
func (Adapter) Describe() db.Description {
	return db.Description{Name: "sqlite", Fields: []db.Field{{Name: "file", Required: true}}, Syntax: syntax}
}

// Open implements db.Adapter. It opens existing files only, since a new one is
// more likely a typo.
func (Adapter) Open(ctx context.Context, target db.Target) (db.Session, error) {
	path := target.Fields["file"]
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, rest)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn, err := driver.OpenConn(path, driver.OpenReadWrite)
	if err != nil {
		return nil, err
	}
	s := &session{conn: conn, path: path}
	// SQLite looks into the file only when it has to.
	if _, err := s.Run(ctx, "pragma schema_version", db.Limit{Rows: 1, Bytes: 100}); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

var errClosed = errors.New("the database is closed")

type session struct {
	mu   sync.Mutex // SQLite wants one call at a time
	conn *driver.Conn
	path string
}

// Ping implements db.Session.
func (s *session) Ping(ctx context.Context) error {
	_, err := s.Run(ctx, "select 1", db.Limit{Rows: 1, Bytes: 100})
	return err
}

// Close implements db.Session.
func (s *session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return nil
	}
	err := s.conn.Close()
	s.conn = nil
	return err
}

// Run implements db.Session.
func (s *session) Run(ctx context.Context, statement string, limit db.Limit) (db.Result, error) {
	return s.runAfter(ctx, "", statement, limit)
}

func (s *session) run(ctx context.Context, statement string, limit db.Limit) (db.Result, error) {
	var result db.Result
	err := s.stoppable(ctx, func() error {
		var err error
		result, err = db.Collect(limit, func(sink db.Sink) error { return s.stream(statement, sink) })
		if slices.Contains(counted, sqltext.FirstWord(statement, syntax)) {
			result.Affected = int64(s.conn.Changes())
		}
		return err
	})
	if err != nil {
		return db.Result{}, err
	}
	return result, nil
}

// stoppable does something with the connection that ends when ctx does.
func (s *session) stoppable(ctx context.Context, work func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return errors.Join(errClosed, db.ErrSessionLost)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.conn.SetInterrupt(ctx.Done())
	defer s.conn.SetInterrupt(nil)

	inside := !s.conn.AutocommitEnabled()
	err := work()
	if driver.ErrCode(err).ToPrimary() == driver.ResultInterrupt && ctx.Err() != nil {
		err = ctx.Err()
	}
	// SQLite does this when a change is stopped, for example, or when the disk is full.
	if err != nil && inside && s.conn.AutocommitEnabled() {
		err = errors.Join(err, db.ErrTransactionUndone)
	}
	return err
}

func (s *session) stream(statement string, sink db.Sink) error {
	if sqltext.FirstWord(statement, syntax) == "" {
		return errors.New("no statement")
	}
	stmt, left, err := s.conn.PrepareTransient(statement)
	if err != nil {
		return err
	}
	if sqltext.FirstWord(statement[len(statement)-left:], syntax) != "" {
		_ = stmt.Finalize() // it hasn't run
		return errors.New("this is more than one statement")
	}
	err = read(stmt, sink)
	// If we have stopped reading, this is what completes the statement, and it can fail.
	// The driver only tells the kind of that failure, and repeats none from before.
	if failed := stmt.Finalize(); failed != nil {
		return fmt.Errorf("%w (%v)", failed, driver.ErrCode(failed))
	}
	return err
}

func read(stmt *driver.Stmt, sink db.Sink) error {
	var names []string
	for i := range stmt.ColumnCount() {
		names = append(names, stmt.ColumnName(i))
	}
	if err := sink.Columns(names); err != nil {
		return err
	}
	for {
		if more, err := stmt.Step(); err != nil || !more {
			return err
		}
		row := make([]db.Value, len(names))
		for i := range row {
			row[i] = readValue(stmt, i)
		}
		if err := sink.Row(row); err != nil {
			return err
		}
	}
}

// readValue goes by the value, because a column can hold any mix of types.
func readValue(stmt *driver.Stmt, i int) db.Value {
	switch stmt.ColumnType(i) {
	case driver.TypeNull:
		return db.Value{}
	case driver.TypeInteger:
		return db.Value{Kind: db.Number, Text: fmt.Sprint(stmt.ColumnInt64(i))}
	case driver.TypeFloat:
		text := db.FormatFloat(stmt.ColumnFloat(i), 64)
		if !strings.ContainsAny(text, ".eIN") { // 1.0 is not the integer 1
			text += ".0"
		}
		return db.Value{Kind: db.Number, Text: text}
	case driver.TypeBlob:
		content := make([]byte, stmt.ColumnLen(i))
		stmt.ColumnBytes(i, content)
		return db.Value{Kind: db.Binary, Text: string(content)}
	case driver.TypeText:
	}
	return db.Value{Kind: db.Text, Text: stmt.ColumnText(i)}
}
