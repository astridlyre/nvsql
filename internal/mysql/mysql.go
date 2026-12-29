// Package mysql connects nvsql to MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
)

// accessDenied is the server's error number for a wrong user or password.
const accessDenied = 1045

// Adapter implements db.Adapter for MySQL 8 and later.
type Adapter struct{}

// Describe implements db.Adapter.
func (Adapter) Describe() db.Description {
	return db.Description{
		Name:     "mysql",
		Password: true,
		Fields: []db.Field{
			{Name: "host", Default: "127.0.0.1"},
			{Name: "port", Default: "3306", Number: true},
			{Name: "user", Required: true},
			{Name: "database"},
			// These mean what they mean to the driver.
			{Name: "tls", Default: "preferred", Choices: []string{"preferred", "true", "false", "skip-verify"}},
		},
	}
}

// Open implements db.Adapter.
func (Adapter) Open(ctx context.Context, target db.Target) (db.Session, error) {
	settings := driver.NewConfig()
	settings.Net = "tcp"
	settings.Addr = net.JoinHostPort(target.Fields["host"], target.Fields["port"])
	settings.User = target.Fields["user"]
	settings.Passwd = target.Password.Reveal()
	settings.DBName = target.Fields["database"]
	settings.TLSConfig = target.Fields["tls"]
	settings.Logger = log.New(io.Discard, "", 0) // it would print over the TUI
	connector, err := driver.NewConnector(settings)
	if err != nil {
		return nil, fmt.Errorf("mysql settings: %w", err)
	}

	pool := sql.OpenDB(connector)
	conn, err := pool.Conn(ctx)
	if err != nil {
		_ = pool.Close()
		return nil, explain(err)
	}
	return &session{pool: pool, conn: conn}, nil
}

// session keeps to a single connection of the pool, because MySQL ties
// variables, temporary tables and the current database to the connection.
type session struct {
	pool *sql.DB
	conn *sql.Conn
}

// Ping implements db.Session.
func (s *session) Ping(ctx context.Context) error {
	return s.conn.PingContext(ctx)
}

// Close implements db.Session.
func (s *session) Close() error {
	err := s.conn.Close()
	if errors.Is(err, sql.ErrConnDone) { // closed before
		err = nil
	}
	return errors.Join(err, s.pool.Close())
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
