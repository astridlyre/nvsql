package mysql

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
)

// server returns the throwaway MySQL that "just test-db" starts. Without it the
// test is skipped, or fails if NVSQL_REQUIRE_DB is set.
func server(t *testing.T) db.Target {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:3399", time.Second)
	if err == nil {
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, err = io.ReadFull(conn, make([]byte, 5)) // MySQL greets first
	}
	if err != nil {
		if os.Getenv("NVSQL_REQUIRE_DB") != "" {
			t.Fatalf("no test database, run: just test-db (%v)", err)
		}
		t.Skipf("no test database, run: just test-db (%v)", err)
	}
	return with(db.Target{Password: db.NewSecret("nvsql-test")},
		"host", "127.0.0.1", "port", "3399", "user", "root", "database", "nvsql_test", "tls", "preferred")
}

func with(target db.Target, pairs ...string) db.Target {
	fields := maps.Clone(target.Fields)
	if fields == nil {
		fields = map[string]string{}
	}
	for i := 0; i < len(pairs); i += 2 {
		fields[pairs[i]] = pairs[i+1]
	}
	return db.Target{Fields: fields, Password: target.Password}
}

func TestDescription(t *testing.T) { dbtest.Describes(t, Adapter{}) }

func TestContract(t *testing.T) {
	good := server(t)
	dbtest.Run(t, dbtest.Subject{Adapter: Adapter{}, Good: good, Broken: map[string]db.Target{
		"nobody listens":   with(good, "port", closedPort(t)),
		"unknown host":     with(good, "host", "no-such-host.invalid"),
		"unknown database": with(good, "database", "no_such_database"),
	}})
}

func closedPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	return port
}

func TestDatabaseIsOptional(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), with(server(t), "database", ""))
	if err != nil {
		t.Fatal(err)
	}
	_ = session.Close()
}

// "true" must really check the certificate; the test server's is self-signed.
func TestTLSModes(t *testing.T) {
	good := server(t)
	for mode, wantErr := range map[string]string{"preferred": "", "skip-verify": "", "false": "", "true": "certificate"} {
		session, err := Adapter{}.Open(t.Context(), with(good, "tls", mode))
		if err == nil {
			_ = session.Close()
		}
		if (wantErr == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), wantErr) {
			t.Errorf("tls %s: error = %v, want %q", mode, err, wantErr)
		}
	}
}

// A tunnel whose far end is gone often accepts connections and then says
// nothing. Giving up must not have to wait for it.
func TestSilentServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	target := with(db.Target{}, "host", host, "port", port, "user", "x", "tls", "false")

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	_, err = Adapter{}.Open(ctx, target)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want a timeout", err)
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("took %v", took)
	}
}

// The driver logs to stderr by default, which would scribble over the TUI. A
// server that hangs up in the middle of its greeting makes it log.
func TestDriverPrintsNothing(t *testing.T) {
	var printed bytes.Buffer
	if err := driver.SetLogger(log.New(&printed, "", 0)); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte{0x4a, 0, 0, 0, 10})
			_ = conn.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	fields := map[string]string{"host": host, "port": port, "user": "x", "tls": "false"}

	// First make sure that this really makes the driver talk.
	loud := driver.NewConfig()
	loud.Net, loud.Addr = "tcp", listener.Addr().String()
	connector, err := driver.NewConnector(loud)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connector.Connect(t.Context()); err == nil || printed.Len() == 0 {
		t.Fatalf("the setup does not make the driver log (error %v)", err)
	}

	printed.Reset()
	if _, err := (Adapter{}).Open(t.Context(), db.Target{Fields: fields}); err == nil {
		t.Error("no error")
	}
	if printed.Len() > 0 {
		t.Errorf("printed %q", printed.String())
	}
}
