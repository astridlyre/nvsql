package postgres

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/secure"
	"flat9.dev/nvsql/internal/sqltext"
)

// syntax holds as long as standard_conforming_strings is on, which Open takes care of.
var syntax = sqltext.Syntax{
	Quotes: []sqltext.Quote{
		{Open: '\'', Close: '\''}, {Prefix: "e", Open: '\'', Close: '\'', Backslash: true}, {Open: '"', Close: '"', Names: true},
	},
	LineComments:   []sqltext.LineComment{{Start: "--", Return: true}},
	NestedComments: true,
	DollarQuotes:   true,
	Compound:       []string{"procedure", "function"}, // BEGIN ATOMIC
	Keywords:       keywords,
	Reserved:       reserved,
	SmallNames:     true,
	Types:          dataTypes,
	Functions:      functions,
	Overloading:    true,
	Implicit:       []string{"pg_catalog"},
	Namespace:      "schema",
	Phrases:        phrases,
	Snippets:       snippets,
	Familiar:       familiar,
	Reshaping:      reshaping,
	Reading:        reading,
	Explained:      explained,
	Measured:       measured,
	Traced:         traced,
	TracesUnrun:    true,
	MeasuresSafely: true,
	Secret:         slices.Concat(sqltext.CommonSecrets, []string{"crypt", "conninfo", "dblink", "subscription", "=program"}),
	Browse:         "select * from <table>",
	Bytes:          `'\x<hex>'::bytea`,
}

// Adapter implements db.Adapter for PostgreSQL 15 and later.
type Adapter struct{}

// tlsModes are what our choices are called in PostgreSQL.
var tlsModes = map[string]string{"preferred": "prefer", "true": "verify-full", "false": "disable", "skip-verify": "require"}

// Describe implements db.Adapter.
func (Adapter) Describe() db.Description {
	return db.Description{
		Name:     "postgres",
		Password: true,
		Host:     "host",
		Port:     "port",
		Syntax:   syntax,
		Fields: slices.Concat([]db.Field{
			{Name: "host", Default: "127.0.0.1"}, // or the folder of a socket
			{Name: "port", Default: "5432", Number: true},
			{Name: "user", Required: true},
			{Name: "database"}, // PostgreSQL takes the one named like the user
		}, secure.Fields),
	}
}

// Open implements db.Adapter.
func (Adapter) Open(ctx context.Context, target db.Target) (db.Session, error) {
	settings, err := settingsFor(target)
	if err != nil {
		return nil, err
	}
	conn, err := pgconn.ConnectConfig(ctx, settings)
	if err != nil {
		return nil, refused(err)
	}
	unverified := !secure.Checked(target.Fields) && !secure.Local(conn.Conn().RemoteAddr())
	s := &session{conn: conn, names: newNames(settings), unverified: unverified}
	s.searchPath() // while it is not busy yet
	return s, nil
}

// settingsFor says where to go and how to get in. The driver would also look into the
// environment and into files such as ~/.pgpass, so whatever we have a setting for is
// given, if only as empty.
func settingsFor(target db.Target) (*pgconn.Config, error) {
	if port := target.Fields["port"]; port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, fmt.Errorf("port %s doesn't exist: it goes from 1 to 65535", port)
		}
	}
	database := target.Fields["database"]
	if database == "" {
		database = target.Fields["user"]
	}
	mode := tlsModes[target.Fields["tls"]]
	pairs := []string{
		"host", target.Fields["host"], "port", target.Fields["port"], "user", target.Fields["user"], "database", database,
		"sslmode", mode, "connect_timeout", "0", "target_session_attrs", "any",
		"sslnegotiation", "postgres", "sslsni", "1", "sslrootcert", "", "min_protocol_version", "", "max_protocol_version", "",
	}
	if name := os.Getenv("PGSERVICE"); name != "" {
		file, err := noService(name)
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.Remove(file) }()
		pairs = append(pairs, "service", name, "servicefile", file)
	}
	var text strings.Builder
	escape := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	for i := 0; i < len(pairs); i += 2 {
		fmt.Fprintf(&text, "%s='%s' ", pairs[i], escape.Replace(pairs[i+1]))
	}
	settings, err := pgconn.ParseConfig(text.String())
	if err != nil {
		if cause := errors.Unwrap(err); cause != nil { // the rest repeats all settings
			err = cause
		}
		return nil, err
	}
	settings.Password = target.Password.Reveal()
	settings.AfterNetConnect = keepSafe
	if secure.Checked(target.Fields) && settings.TLSConfig != nil { // a socket has none
		if settings.TLSConfig, err = secure.Config(target.Fields); err != nil {
			return nil, err
		}
	}
	settings.RuntimeParams = map[string]string{
		"application_name": "nvsql", "client_encoding": "UTF8", "standard_conforming_strings": "on",
	}
	return settings, nil
}

// keepSafe runs before each attempt to log in, once it is clear whether that one is
// encrypted, and whom we have reached. Without encryption nothing leaves this machine, and
// the driver must refuse to send the password as it is. What proves that we know it is fine.
func keepSafe(_ context.Context, attempt *pgconn.Config, conn net.Conn) (net.Conn, error) {
	attempt.RequireAuth = "" // the attempt before may have been another
	_, encrypted := conn.(*tls.Conn)
	switch {
	case encrypted, conn.RemoteAddr().Network() == "unix":
		return conn, nil
	case secure.Local(conn.RemoteAddr()):
		attempt.RequireAuth = noPassword
		return conn, nil
	case attempt.TLSConfig == nil:
		return nil, secure.ErrOff
	}
	return nil, secure.ErrUnable // it was preferred, and this is the attempt without
}

// noPassword is what the driver repeats when it has refused.
const noPassword = "!password"

// noEncryption is what the driver says if the server can't encrypt.
const noEncryption = "server refused TLS connection"

// noService writes a file in which a service exists and has no settings. The driver looks
// up the one from the environment, whatever we say.
func noService(name string) (path string, err error) {
	file, err := os.CreateTemp("", "nvsql-service-")
	if err != nil {
		return "", err
	}
	_, err = file.WriteString("[" + name + "]\n")
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(file.Name()) // the first problem is the one to report
	}
	return file.Name(), err
}

// Unverified implements db.Unverified.
func (s *session) Unverified() bool { return s.unverified }

// Ping implements db.Session. It works in a transaction that failed too.
func (s *session) Ping(ctx context.Context) error {
	s.busy.Lock()
	defer s.busy.Unlock()
	return s.conn.Ping(ctx)
}

// Close implements db.Session.
func (s *session) Close() error {
	if s.names != nil {
		s.names.close()
	}
	// Somebody may still be asking for the search path. A server that doesn't answer them
	// won't keep us either.
	impatient := time.AfterFunc(cancelTimeout, func() { _ = s.conn.Conn().SetDeadline(time.Now()) })
	defer impatient.Stop()
	s.busy.Lock()
	defer s.busy.Unlock()
	if s.conn.IsClosed() {
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), cancelTimeout)
	defer stop()
	return s.conn.Close(ctx)
}

// refused explains why there is no connection, without repeating the settings.
func refused(err error) error {
	var refusal *pgconn.PgError
	if errors.As(err, &refusal) {
		if refusal.Code == wrongPassword {
			return rejected{complaint{refusal}}
		}
		return complaint{refusal}
	}
	var failed *pgconn.ConnectError
	if !errors.As(err, &failed) {
		return err
	}
	// It tries every address, with TLS and without, and lists what came of each.
	if strings.Contains(err.Error(), strconv.Quote(noPassword)+" failed") {
		return db.ErrPasswordExposed
	}
	if errors.Is(err, secure.ErrOff) {
		return secure.ErrOff
	}
	var unknown *net.DNSError
	if errors.As(err, &unknown) {
		return unknown
	}
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Op == "dial" {
		return dial
	}
	err = failed.Unwrap()
	if several, ok := err.(interface{ Unwrap() []error }); ok {
		// That there is no encryption explains nothing if it went on without.
		attempts := slices.DeleteFunc(slices.Clone(several.Unwrap()), func(err error) bool {
			return errors.Is(err, secure.ErrUnable) || strings.Contains(err.Error(), noEncryption)
		})
		switch {
		case len(attempts) > 0:
			err = attempts[0]
		case errors.Is(err, secure.ErrUnable):
			return secure.ErrUnable
		default:
			return secure.ErrRefused
		}
	}
	if cause := errors.Unwrap(err); cause != nil {
		return cause
	}
	return err
}

const wrongPassword = "28P01"

// rejected is an error from PostgreSQL that also counts as db.ErrPasswordRejected.
type rejected struct{ complaint }

func (rejected) Is(target error) bool { return target == db.ErrPasswordRejected }
