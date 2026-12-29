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
	Reshaping:    reshaping,
	Reading:      reading,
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return db.Result{}, errors.Join(errClosed, db.ErrSessionLost)
	}
	if err := ctx.Err(); err != nil {
		return db.Result{}, err
	}
	s.conn.SetInterrupt(ctx.Done())
	defer s.conn.SetInterrupt(nil)

	result, err := s.read(statement, limit)
	if driver.ErrCode(err).ToPrimary() == driver.ResultInterrupt && ctx.Err() != nil {
		return db.Result{}, ctx.Err()
	}
	return result, err
}

func (s *session) read(statement string, limit db.Limit) (db.Result, error) {
	verb := sqltext.FirstWord(statement, syntax)
	if verb == "" {
		return db.Result{}, errors.New("no statement")
	}
	stmt, left, err := s.conn.PrepareTransient(statement)
	if err != nil {
		return db.Result{}, err
	}
	defer func() { _ = stmt.Finalize() }()
	if sqltext.FirstWord(statement[len(statement)-left:], syntax) != "" {
		return db.Result{}, errors.New("this is more than one statement")
	}

	result := db.Result{Affected: db.Unknown}
	for i := range stmt.ColumnCount() {
		result.Columns = append(result.Columns, stmt.ColumnName(i))
	}
	for size := 0; ; {
		more, err := stmt.Step()
		if err != nil {
			return db.Result{}, err
		}
		if !more {
			break
		}
		if len(result.Rows) >= limit.Rows || size >= limit.Bytes {
			result.Truncated = true
			break
		}
		row := make([]db.Value, len(result.Columns))
		for i := range row {
			row[i] = readValue(stmt, i)
			size += len(row[i].Text)
		}
		result.Rows = append(result.Rows, row)
	}
	if slices.Contains(counted, verb) {
		result.Affected = int64(s.conn.Changes())
	}
	return result, nil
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
