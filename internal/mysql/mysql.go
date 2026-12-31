// Package mysql connects nvsql to MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/secure"
	"flat9.dev/nvsql/internal/sqltext"
)

// accessDenied is the server's error number for a wrong user or password.
const accessDenied = 1045

// syntax holds for the default SQL mode, without ANSI_QUOTES. The mode decides
// about backslashes too.
var syntax = sqltext.Syntax{
	Quotes:           []sqltext.Quote{{Open: '\'', Close: '\'', Backslash: true}, {Open: '"', Close: '"', Backslash: true}, {Open: '`', Close: '`', Names: true}},
	LineComments:     []sqltext.LineComment{{Start: "--", NeedsSpace: true}, {Start: "#"}},
	LiveComment:      "/*!",
	Compound:         []string{"procedure", "function", "trigger", "event"},
	DelimiterCommand: true,
	Keywords:         keywords,
	Functions:        functions,
	Familiar:         familiar,
	Phrases:          phrases,
	Snippets:         snippets,
	Reshaping:        reshaping,
	Reading:          reading,
	Secret:           slices.Concat(sqltext.CommonSecrets, []string{"identified", "aes_encrypt", "aes_decrypt"}),
	Browse:           "select * from <table>",
	Bytes:            "x'<hex>'",
	Explained:        explained,
	Measured:         measured,
	Traced:           traced,
	BackslashVaries:  true,
}

// Adapter implements db.Adapter for MySQL 8 and later.
type Adapter struct{}

// Describe implements db.Adapter.
func (Adapter) Describe() db.Description {
	return db.Description{
		Name:     "mysql",
		Password: true,
		Host:     "host",
		Port:     "port",
		Syntax:   syntax,
		Fields: slices.Concat([]db.Field{
			{Name: "host", Default: "127.0.0.1"},
			{Name: "port", Default: "3306", Number: true},
			{Name: "user", Required: true},
			{Name: "database"},
		}, secure.Fields),
	}
}

// Open implements db.Adapter.
func (Adapter) Open(ctx context.Context, target db.Target) (db.Session, error) {
	connector, err := connect(target)
	if err != nil {
		return nil, err
	}
	pool := sql.OpenDB(connector)
	conn, err := pool.Conn(ctx)
	if err != nil {
		_ = pool.Close() // it is empty
		return nil, explain(err)
	}
	s := &session{pool: pool, lines: connector, conn: conn, killer: sql.OpenDB(connector)}
	if s.line, err = connector.lineOf(conn); err != nil {
		return nil, errors.Join(err, s.Close(), db.ErrSessionLost)
	}
	s.unverified = connector.elsewhere.Load() && !secure.Checked(target.Fields)
	s.killer.SetMaxIdleConns(-1)
	s.pool.SetConnMaxIdleTime(idleTime)
	release := s.line.endWith(ctx)
	err = conn.QueryRowContext(ctx, "select connection_id()").Scan(&s.id)
	if !release() && err == nil {
		err = ctx.Err() // it came too late: the line is closed
	}
	if err != nil {
		return nil, errors.Join(explain(err), s.Close())
	}
	return s, nil
}

// idleTime is how long a connection for looking up names is kept. After a longer time a
// firewall may have forgotten it, and nobody would answer.
const idleTime = 30 * time.Second

// session keeps to a single connection of the pool, because MySQL ties
// variables, temporary tables and the current database to the connection.
type session struct {
	pool   *sql.DB
	lines  *connector // that opened them
	killer *sql.DB    // keeps no connection
	busy   sync.Mutex // held while conn is in use, as the driver drops it if two use it at once
	conn   *sql.Conn
	line   *line  // of conn
	id     uint64 // what the server calls the connection

	unverified bool
}

// Unverified implements db.Unverified.
func (s *session) Unverified() bool { return s.unverified }

// aside returns a connection for what must not wait for a query. It ends with ctx, whatever
// it is doing.
func (s *session) aside(ctx context.Context) (conn *sql.Conn, release func(), err error) {
	if conn, err = s.pool.Conn(ctx); err != nil {
		return nil, nil, explain(err)
	}
	line, err := s.lines.lineOf(conn)
	if err != nil {
		return nil, nil, errors.Join(err, conn.Close())
	}
	keep := line.endWith(ctx)
	return conn, func() {
		keep()
		_ = conn.Close() // it goes back to the pool
	}, nil
}

// Ping implements db.Session.
func (s *session) Ping(ctx context.Context) error {
	s.busy.Lock()
	defer s.busy.Unlock()
	return s.conn.PingContext(ctx)
}

// Close implements db.Session.
func (s *session) Close() error {
	err := s.conn.Close()
	if errors.Is(err, sql.ErrConnDone) { // closed before
		err = nil
	}
	return errors.Join(err, s.killer.Close(), s.pool.Close())
}

func explain(err error) error {
	var refusal *driver.MySQLError
	if errors.As(err, &refusal) && refusal.Number == accessDenied {
		return rejected{refusal}
	}
	return err
}

// rejected is an error from MySQL that also counts as db.ErrPasswordRejected.
type rejected struct{ *driver.MySQLError }

func (r rejected) Error() string { return r.Message }

func (r rejected) Is(target error) bool { return target == db.ErrPasswordRejected }
