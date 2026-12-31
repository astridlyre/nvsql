package mysql

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// killTimeout is how long a KILL QUERY gets, and how long its victim gets to
// stop, before we give up on the connection.
const killTimeout = 5 * time.Second

// killPause is how long we wait before we ask again. It doubles each time.
const killPause = 50 * time.Millisecond

// counted are the statements that change rows and return none. The driver
// tells the number only when asked to run them that way, and asking the server
// afterwards would wipe its warnings.
var counted = []string{"insert", "update", "delete", "replace", "load"}

// Run implements db.Session.
func (s *session) Run(ctx context.Context, statement string, limit db.Limit) (db.Result, error) {
	return s.runAfter(ctx, "", statement, limit)
}

// runAfter runs a statement with something before it. Mistakes are those in the
// statement.
func (s *session) runAfter(ctx context.Context, before, statement string, limit db.Limit) (db.Result, error) {
	result, err := s.run(ctx, before+statement, limit)
	return result, mistaken(err, before, statement)
}

func (s *session) run(ctx context.Context, statement string, limit db.Limit) (db.Result, error) {
	if sqltext.FirstWord(statement, syntax) == "" {
		return db.Result{}, errors.New("no statement")
	}
	var result db.Result
	err := s.stoppable(ctx, func(hard context.Context) error {
		var err error
		result, err = s.read(hard, ctx, statement, limit)
		return err
	})
	if err != nil {
		return db.Result{}, err
	}
	if ctx.Err() != nil && result.Columns != nil {
		// Some statements, such as SELECT SLEEP(9), end early without an error.
		return db.Result{}, ctx.Err()
	}
	return result, nil
}

// stoppable does something with the connection that ends when ctx does.
//
// The driver cancels by dropping the connection, and with it the user's
// transaction and temporary tables. So work gets another context, and we ask
// the server to stop the statement instead.
func (s *session) stoppable(ctx context.Context, work func(hard context.Context) error) error {
	s.busy.Lock()
	defer s.busy.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	hard, end := context.WithCancel(context.Background())
	defer end()
	abandon := func() {
		end()
		_ = s.line.Close() // while it skips rows, the driver doesn't look at its context
	}
	release := s.killWhenCancelled(ctx, abandon)
	err := work(hard)
	release()
	if err != nil {
		return s.explainRun(ctx, err)
	}
	return nil
}

// killWhenCancelled watches ctx until release is called. After that no KILL is
// under way any more, so it can't hit the next statement.
func (s *session) killWhenCancelled(ctx context.Context, abandon func()) (release func()) {
	finished := make(chan struct{})
	var watcher sync.WaitGroup
	watcher.Go(func() {
		select {
		case <-finished:
			return
		case <-ctx.Done():
		}
		if !s.insist(finished) {
			abandon()
		}
	})
	return func() {
		close(finished)
		watcher.Wait()
	}
}

// insist kills the running statement until it has stopped. Once is not enough: MySQL
// forgets a KILL that overtakes the statement.
func (s *session) insist(finished <-chan struct{}) (stopped bool) {
	if s.kill() != nil {
		return false
	}
	patience := time.After(killTimeout)
	for pause := killPause; ; pause *= 2 {
		select {
		case <-finished:
			return true
		case <-patience:
			return false
		case <-time.After(pause):
			_ = s.kill() // the first one may still work
		}
	}
}

// kill stops the running statement, over a second connection that is new: an old one may
// be dead without our knowing.
func (s *session) kill() error {
	ctx, cancel := context.WithTimeout(context.Background(), killTimeout)
	defer cancel()
	_, err := s.killer.ExecContext(ctx, fmt.Sprintf("kill query %d", s.id))
	return err
}

func (s *session) read(hard, wanted context.Context, statement string, limit db.Limit) (db.Result, error) {
	if slices.Contains(counted, sqltext.FirstWord(statement, syntax)) {
		done, err := s.conn.ExecContext(hard, statement)
		if err != nil {
			return db.Result{}, err
		}
		affected, err := done.RowsAffected()
		return db.Result{Affected: affected}, err
	}
	return db.Collect(limit, func(sink db.Sink) error { return s.stream(hard, wanted, statement, sink) })
}

// stream gives rows to the sink for as long as wanted lasts. What the server still
// sends after that is skipped until it has stopped: the sooner it is out of the way,
// the sooner the session is free.
func (s *session) stream(hard, wanted context.Context, statement string, sink db.Sink) error {
	rows, err := s.conn.QueryContext(hard, statement)
	if err != nil {
		return err
	}
	err = pass(rows, wanted, sink)
	call := sqltext.FirstWord(statement, syntax) == "call"
	if err != nil && !call {
		// Closing reads whatever is left, which could take hours. Killing a
		// procedure is no option, though: it may have more to do than this query.
		_ = s.kill() // if this fails, ctrl+c tries again
	}
	for call && rows.NextResultSet() {
		if sink.Another != nil {
			sink.Another()
		}
	}
	// What follows the first rows of a procedure can fail as well.
	failed := errors.Join(rows.Err(), rows.Close())
	var refusal *driver.MySQLError // after a KILL that is what we want
	if err == nil || failed != nil && (call || !errors.As(failed, &refusal)) {
		return failed
	}
	return err
}

func pass(rows *sql.Rows, wanted context.Context, sink db.Sink) error {
	types, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	var names []string
	for _, t := range types {
		names = append(names, t.Name())
	}
	err = sink.Columns(names)
	for err == nil && rows.Next() {
		if wanted.Err() != nil {
			continue
		}
		var row []db.Value
		if row, err = readRow(rows, types); err == nil {
			err = sink.Row(row)
		}
	}
	if err != nil {
		return err
	}
	return rows.Err()
}

func readRow(rows *sql.Rows, types []*sql.ColumnType) ([]db.Value, error) {
	raw := make([]any, len(types))
	targets := make([]any, len(types))
	for i := range raw {
		targets[i] = &raw[i]
	}
	if err := rows.Scan(targets...); err != nil {
		return nil, err
	}
	row := make([]db.Value, len(types))
	for i, value := range raw {
		row[i] = toValue(value, types[i].DatabaseTypeName())
	}
	return row, nil
}

// kinds says how to show the types that arrive as bytes. All others are text.
var kinds = map[string]db.Kind{
	"DECIMAL": db.Number, "UNSIGNED BIGINT": db.Number, "YEAR": db.Number,
	"BINARY": db.Binary, "VARBINARY": db.Binary, "GEOMETRY": db.Binary, "VECTOR": db.Binary,
	"TINYBLOB": db.Binary, "BLOB": db.Binary, "MEDIUMBLOB": db.Binary, "LONGBLOB": db.Binary,
}

func toValue(value any, columnType string) db.Value {
	switch value := value.(type) {
	case nil:
		return db.Value{}
	case []byte:
		if columnType == "BIT" && len(value) <= 8 {
			number := binary.BigEndian.Uint64(append(make([]byte, 8-len(value)), value...))
			return db.Value{Kind: db.Number, Text: fmt.Sprint(number)}
		}
		kind, known := kinds[columnType]
		if !known {
			kind = db.Text
		}
		return db.Value{Kind: kind, Text: string(value)}
	case float32:
		return db.Value{Kind: db.Number, Text: db.FormatFloat(float64(value), 32)}
	case float64:
		return db.Value{Kind: db.Number, Text: db.FormatFloat(value, 64)}
	}
	return db.Value{Kind: db.Number, Text: fmt.Sprint(value)} // the integers
}

const (
	interrupted = 1317
	deadlock    = 1213
)

// fatal are the errors after which the server hangs up: shutting down, killed,
// and idle for too long.
var fatal = []uint16{1053, 3169, 4031}

func (s *session) explainRun(ctx context.Context, err error) error {
	var refusal *driver.MySQLError
	if errors.As(err, &refusal) {
		switch {
		case refusal.Number == interrupted && ctx.Err() != nil:
			return ctx.Err()
		case slices.Contains(fatal, refusal.Number):
			return errors.Join(err, db.ErrSessionLost)
		case refusal.Number == deadlock:
			return errors.Join(err, db.ErrTransactionUndone)
		}
		return err
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	// The driver itself has a complaint. Find out what that means for us.
	check, cancel := context.WithTimeout(context.Background(), killTimeout)
	defer cancel()
	if s.conn.PingContext(check) != nil {
		return errors.Join(err, db.ErrSessionLost)
	}
	return err
}
