package mysql

import (
	"bytes"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
	"flat9.dev/nvsql/internal/secure"
)

type lockedBuffer struct {
	mu   sync.Mutex
	text []byte
}

func (b *lockedBuffer) Write(text []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.text = append(b.text, text...)
	return len(text), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.text)
}

// between stands between us and the test server, at the given host. With a certificate it
// reads along, as anybody could who pretends to be the server. Without one it says that
// the server can't encrypt.
func between(t *testing.T, host string, certificate *tls.Config) (target db.Target, heard *lockedBuffer) {
	t.Helper()
	good := server(t)
	listener, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	heard = &lockedBuffer{}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = client.Close() }()
				real, err := net.Dial("tcp", net.JoinHostPort(good.Fields["host"], good.Fields["port"]))
				if err != nil {
					return
				}
				defer func() { _ = real.Close() }()
				if relay(client, real, certificate, heard) != nil {
					return
				}
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	return with(good, "host", host, "port", port), heard
}

func relay(client, real net.Conn, certificate *tls.Config, heard io.Writer) error {
	greeting, err := packet(real)
	if err != nil {
		return err
	}
	if certificate == nil {
		// After the version come a number, 8 bytes of the challenge and a blank, then what
		// the server can do. Encryption is the bit 0x0800.
		version := bytes.IndexByte(greeting[5:], 0)
		greeting[5+version+1+4+8+1+1] &^= 0x08
	}
	if _, err := client.Write(greeting); err != nil {
		return err
	}
	if certificate != nil {
		wish, err := packet(client)
		if err != nil {
			return err
		}
		if _, err := real.Write(wish); err != nil {
			return err
		}
		if len(wish) == 4+32 { // it wants to encrypt
			client, real = tls.Server(client, certificate), tls.Client(real, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // only for tests
		}
	}
	go func() {
		_, _ = io.Copy(client, real)
		_ = client.Close()
	}()
	_, err = io.Copy(io.MultiWriter(real, heard), client)
	return err
}

func packet(from io.Reader) ([]byte, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(from, head); err != nil {
		return nil, err
	}
	body := make([]byte, int(head[0])|int(head[1])<<8|int(head[2])<<16)
	_, err := io.ReadFull(from, body)
	return append(head, body...), err
}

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
			target, heard := between(t, tt.host, tt.certificate)
			session, err := Adapter{}.Open(t.Context(), with(target, tt.fields...))
			if err == nil {
				defer func() { _ = session.Close() }()
			}
			switch {
			case !errors.Is(err, tt.problem) && tt.complaint == "":
				t.Fatalf("%v, want %v", err, tt.problem)
			case tt.complaint != "" && (err == nil || !strings.Contains(err.Error(), tt.complaint)):
				t.Fatalf("%v, want %q", err, tt.complaint)
			case err != nil:
				if len(heard.String()) > 0 {
					t.Errorf("sent %q before it refused", heard)
				}
				return
			}
			if got := session.(db.Unverified).Unverified(); got != tt.unverified {
				t.Errorf("unverified: %v", got)
			}
		})
	}
}

// Names and cancelling use connections of their own.
func TestLaterConnectionsNeedEncryptionToo(t *testing.T) {
	target, _ := between(t, dbtest.Elsewhere(t), nil)
	pools, err := connect(with(target, "tls", "preferred"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := pools.Connect(t.Context()); !errors.Is(explain(err), secure.ErrUnable) {
			t.Errorf("%v", err)
		}
	}
}
