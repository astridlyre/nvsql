package postgres

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
	"flat9.dev/nvsql/internal/secure"
)

// Only on this machine may a connection go without encryption, and the settings can't
// change that. Who isn't sure whom it talks to says so.
func TestElsewhereNeedsEncryption(t *testing.T) {
	certified := httptest.NewUnstartedServer(nil)
	certified.StartTLS()
	defer certified.Close()
	ours := &tls.Config{Certificates: certified.TLS.Certificates} //nolint:gosec // only for tests
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certified.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	const here = "127.0.0.1"
	there := dbtest.Elsewhere(t)
	for _, tt := range []struct {
		name, host  string
		certificate *tls.Config // nil if the server can't encrypt
		fields      []string
		problem     error
		complaint   string
		unverified  bool
	}{
		{"here, encrypted", here, ours, []string{"tls", "preferred"}, nil, "", false},
		{"here, not encrypted", here, ours, []string{"tls", "false"}, nil, "", false},
		{"here, can't", here, nil, []string{"tls", "preferred"}, nil, "", false},
		{"here, but must", here, nil, []string{"tls", "skip-verify"}, secure.ErrRefused, "", false},
		{"there, encrypted", there, ours, []string{"tls", "preferred"}, nil, "", true},
		{"there, must be encrypted", there, ours, []string{"tls", "skip-verify"}, nil, "", true},
		{"there, can't", there, nil, []string{"tls", "preferred"}, secure.ErrUnable, "", false},
		{"there, switched off", there, ours, []string{"tls", "false"}, secure.ErrOff, "", false},
		{"there, not the right one", there, ours, []string{"tls", "true"}, nil, "certificate", false},
		{"there, the right one", there, ours, []string{"tls", "true", "tls_ca", ca, "tls_server_name", "example.com"}, nil, "", false},
		{"there, another name", there, ours, []string{"tls", "true", "tls_ca", ca}, nil, "certificate", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := pretend(t, "tcp", net.JoinHostPort(tt.host, "0"), tt.certificate)
			opened, err := Adapter{}.Open(t.Context(), with(server.target(""), tt.fields...))
			if err == nil {
				defer func() { _ = opened.Close() }()
			}
			switch {
			case !errors.Is(err, tt.problem) && tt.complaint == "":
				t.Fatalf("%v, want %v", err, tt.problem)
			case tt.complaint != "" && (err == nil || !strings.Contains(err.Error(), tt.complaint)):
				t.Fatalf("%v, want %q", err, tt.complaint)
			case err != nil:
				if server.last() != nil {
					t.Errorf("sent %v before it refused", server.last())
				}
				return
			}
			if got := opened.(db.Unverified).Unverified(); got != tt.unverified {
				t.Errorf("unverified: %v", got)
			}
		})
	}
}

// Files that psql reads must not decide for us, only the config.
func TestOnlyTheConfigNamesAuthorities(t *testing.T) {
	certified := httptest.NewUnstartedServer(nil)
	certified.StartTLS()
	defer certified.Close()
	folder := t.TempDir()
	ca := filepath.Join(folder, "root.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certified.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGSSLROOTCERT", ca)
	server := pretend(t, "tcp", "127.0.0.1:0", &tls.Config{Certificates: certified.TLS.Certificates}) //nolint:gosec // only for tests
	if _, err := (Adapter{}).Open(t.Context(), server.target("true")); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("error = %v", err)
	}
	t.Setenv("PGSSLROOTCERT", filepath.Join(folder, "missing.crt"))
	opened, err := Adapter{}.Open(t.Context(), server.target("skip-verify"))
	if err != nil {
		t.Fatalf("a file that doesn't count: %v", err)
	}
	_ = opened.Close()
}

// With "preferred" it goes on without encryption, and what fails then is what matters.
func TestTheLastAttemptExplains(t *testing.T) {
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
			_, _ = conn.Read(make([]byte, 1000)) // it wants to encrypt, or to log in
			_, _ = conn.Write([]byte("N"))
			_ = conn.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	_, err = Adapter{}.Open(t.Context(), with(db.Target{}, "host", host, "port", port, "user", "x", "tls", "preferred"))
	if err == nil || errors.Is(err, secure.ErrRefused) || strings.Contains(err.Error(), "TLS") {
		t.Errorf("error = %v", err)
	}
}
