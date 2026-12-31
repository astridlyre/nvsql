package mysql

import (
	"context"
	sqldriver "database/sql/driver"
	"errors"
	"io"
	"log"
	"net"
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
	line, err := dialer.DialContext(ctx, "tcp", c.settings.Addr)
	if err != nil {
		return nil, err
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
	conn, err := inner.Connect(ctx)
	if err == nil {
		return conn, nil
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

// Driver implements the Connector of database/sql.
func (c *connector) Driver() sqldriver.Driver { return driver.MySQLDriver{} }
