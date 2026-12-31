package postgres

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
)

// A server can ask for the password as it is. Then others could read it on the way,
// unless the connection is encrypted or doesn't leave the machine.
func TestPasswordsAreNotExposed(t *testing.T) {
	certified := httptest.NewUnstartedServer(nil)
	certified.StartTLS()
	defer certified.Close()
	folder := t.TempDir()
	secure := pretend(t, "tcp", "127.0.0.1:0", &tls.Config{Certificates: certified.TLS.Certificates}) //nolint:gosec // only for tests
	plain := pretend(t, "tcp", "127.0.0.1:0", nil)
	socket := pretend(t, "unix", filepath.Join(folder, ".s.PGSQL.5432"), nil)
	for _, p := range []*pretender{secure, plain, socket} {
		p.mu.Lock()
		p.curious = true
		p.mu.Unlock()
	}
	here := with(db.Target{}, "host", folder, "port", "5432", "user", "x", "tls", "preferred")
	for _, tt := range []struct {
		name   string
		server *pretender
		target db.Target
		sent   bool
	}{
		{"encrypted", secure, secure.target("preferred"), true},
		{"encrypted, always", secure, secure.target("skip-verify"), true},
		{"not encrypted, on purpose", secure, secure.target("false"), false},
		{"the server can't encrypt", plain, plain.target("preferred"), false},
		{"not encrypted", plain, plain.target("false"), false},
		{"on this machine", socket, here, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.server.mu.Lock()
			tt.server.arrivals = nil
			tt.server.mu.Unlock()
			tt.target.Password = db.NewSecret("open sesame")
			opened, err := Adapter{}.Open(t.Context(), tt.target)
			if err == nil {
				_ = opened.Close()
			}
			if tt.sent && err != nil || !tt.sent && (!errors.Is(err, db.ErrPasswordExposed) || errors.Is(err, db.ErrPasswordRejected)) {
				t.Errorf("error = %v", err)
			}
			for deadline := time.Now().Add(5 * time.Second); tt.server.last() == nil && time.Now().Before(deadline); {
				time.Sleep(time.Millisecond)
			}
			tt.server.mu.Lock()
			defer tt.server.mu.Unlock()
			if len(tt.server.arrivals) == 0 {
				t.Fatal("nobody came")
			}
			for _, arrival := range tt.server.arrivals {
				if password := arrival["password"]; (password == "open sesame") != tt.sent {
					t.Errorf("the server got %q", password)
				}
			}
		})
	}
}

// Attempts share their settings, so what holds for one must not stay for the next.
func TestEachAttemptIsJudgedAnew(t *testing.T) {
	server := pretend(t, "tcp", "127.0.0.1:0", nil)
	conn, err := net.Dial("tcp", server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	settings := &pgconn.Config{}
	for i, conn := range []net.Conn{conn, tls.Client(conn, nil), conn} {
		if _, err := keepSafe(t.Context(), settings, conn); err != nil {
			t.Fatal(err)
		}
		if refuses := settings.RequireAuth == noPassword; refuses != (i != 1) {
			t.Errorf("attempt %d: %q", i, settings.RequireAuth)
		}
	}
}

// The second connection comes with the same settings, and often much later.
func TestSecondConnectionExposesNothing(t *testing.T) {
	plain := pretend(t, "tcp", "127.0.0.1:0", nil)
	target := plain.target("preferred")
	target.Password = db.NewSecret("open sesame")
	s := open(t, target)
	plain.mu.Lock()
	plain.curious = true
	plain.mu.Unlock()
	if _, err := s.names.ask(t.Context(), query{text: "select 1", columns: 1}); !errors.Is(err, db.ErrPasswordExposed) {
		t.Errorf("error = %v", err)
	}
}
