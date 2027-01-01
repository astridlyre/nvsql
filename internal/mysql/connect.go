package mysql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/secure"
)

// connector opens every connection of a session. The driver only knows the name of the
// server, so we dial, and decide by the address that answered.
type connector struct {
	settings  *driver.Config
	preferred bool // encryption is, but it can go without
	elsewhere atomic.Bool
	lines     sync.Map // of each sqldriver.Conn
}

func connect(target db.Target) (*connector, error) {
	encryption, err := secure.Config(target.Fields)
	if err != nil {
		return nil, err
	}
	settings := driver.NewConfig()
	settings.Net = "tcp"
	settings.Addr = net.JoinHostPort(target.Fields["host"], target.Fields["port"])
	settings.User = target.Fields["user"]
	settings.Passwd = target.Password.Reveal()
	settings.DBName = target.Fields["database"]
	settings.TLS = encryption
	settings.Logger = log.New(io.Discard, "", 0) // it would print over the TUI
	return &connector{settings: settings, preferred: target.Fields["tls"] == "preferred"}, nil
}

// Connect implements the Connector of database/sql.
func (c *connector) Connect(ctx context.Context) (sqldriver.Conn, error) {
	var dialer net.Dialer
	dialled, err := dialer.DialContext(ctx, "tcp", c.settings.Addr)
	if err != nil {
		return nil, err
	}
	line := &line{TCPConn: dialled.(*net.TCPConn)}
	line.forget = func() {
		c.lines.Range(func(conn, other any) bool {
			if other == any(line) {
				c.lines.Delete(conn)
			}
			return true
		})
	}
	local := secure.Local(line.RemoteAddr())
	c.elsewhere.Store(!local)
	if !local && c.settings.TLS == nil {
		_ = line.Close() // nothing was said yet, here and below
		return nil, secure.ErrOff
	}
	settings := c.settings.Clone()
	settings.AllowFallbackToPlaintext = local && c.preferred
	settings.DialFunc = func(context.Context, string, string) (net.Conn, error) { return line, nil }
	inner, err := driver.NewConnector(settings)
	if err != nil {
		_ = line.Close()
		return nil, err
	}
	var conn sqldriver.Conn
	err = line.endWith(ctx, func() (err error) { conn, err = inner.Connect(ctx); return err })
	if err == nil {
		c.lines.Store(conn, line)
		return conn, nil
	}
	if conn != nil { // it came too late
		_ = conn.Close()
	}
	_ = line.Close()
	switch {
	case errors.Is(err, driver.ErrNoTLS) && c.preferred:
		return nil, secure.ErrUnable
	case errors.Is(err, driver.ErrNoTLS):
		return nil, secure.ErrRefused
	}
	return nil, err
}

// line is what a connection talks over. While the driver skips the rest of a result it
// doesn't look at its context, not even while it connects, so only closing the line ends
// that. Whatever may take long needs endWith or, for a query of the user, stoppable.
type line struct {
	*net.TCPConn // not net.Conn, or the driver could not check whether it is still open
	forget       func()
}

func (l *line) Close() error {
	l.forget()
	return l.TCPConn.Close()
}

// endWith does some work with the line, and closes it when ctx ends. Then that is the reason
// it returns, as the driver may notice first that the line is closed.
func (l *line) endWith(ctx context.Context, work func() error) error {
	release := context.AfterFunc(ctx, func() { _ = l.Close() })
	err := work()
	if !release() {
		return ctx.Err()
	}
	return err
}

// lineOf returns the line of a connection from one of our pools.
func (c *connector) lineOf(conn *sql.Conn) (found *line, err error) {
	err = conn.Raw(func(inner any) error {
		value, ok := c.lines.Load(inner)
		if !ok {
			return errors.New("the connection has just been closed")
		}
		found = value.(*line)
		return nil
	})
	return found, err
}

// Driver implements the Connector of database/sql.
func (c *connector) Driver() sqldriver.Driver { return driver.MySQLDriver{} }
