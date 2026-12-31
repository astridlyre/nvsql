package secure

import (
	"crypto/tls"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocal(t *testing.T) {
	for address, want := range map[string]bool{
		"127.0.0.1": true, "127.8.9.10": true, "::1": true, "::ffff:127.0.0.1": true,
		"10.0.0.1": false, "192.168.1.5": false, "172.17.0.2": false, "169.254.1.1": false, "8.8.8.8": false,
		"fe80::1": false, "fd00::1": false, "::": false, "0.0.0.0": false, "::ffff:10.0.0.1": false,
	} {
		if got := Local(&net.TCPAddr{IP: net.ParseIP(address), Port: 3306}); got != want {
			t.Errorf("%s: %v", address, got)
		}
	}
	if !Local(&net.UnixAddr{Name: "/run/postgresql/.s.PGSQL.5432", Net: "unix"}) {
		t.Error("a socket is on this machine")
	}
	if Local(nil) || Local(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}) {
		t.Error("what we don't know isn't local")
	}
}

// The server's certificate is for example.com and 127.0.0.1, and signed by nobody we know.
func TestConfig(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ErrorLog = nil
	server.StartTLS()
	defer server.Close()
	folder := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	ours := write("ours.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
	t.Setenv("HOME", folder)

	for _, tt := range []struct {
		name            string
		tls, ca, server string
		problem         string // of Config, or of the handshake
	}{
		{"nobody checks", "preferred", "", "", ""},
		{"nobody checks, on purpose", "skip-verify", "", "", ""},
		{"an unknown authority", "true", "", "", "unknown authority"},
		{"our own authority", "true", ours, "", ""},
		{"at home", "true", "~/ours.pem", "", ""},
		{"another name in the certificate", "true", ours, "example.com", ""},
		{"not that name", "true", ours, "db.internal", "db.internal"},
		{"no such file", "true", filepath.Join(folder, "missing.pem"), "", "missing.pem"},
		{"no certificate in it", "true", write("empty.pem", "hello"), "", "no certificate"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config, err := Config(map[string]string{"host": "127.0.0.1", "tls": tt.tls, "tls_ca": tt.ca, "tls_server_name": tt.server})
			if err == nil {
				if config == nil {
					t.Fatal("not encrypted")
				}
				var conn *tls.Conn
				if conn, err = tls.Dial("tcp", server.Listener.Addr().String(), config); err == nil {
					_ = conn.Close()
				}
			}
			if (tt.problem == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.problem) {
				t.Errorf("%v, want %q", err, tt.problem)
			}
			if Checked(map[string]string{"tls": tt.tls}) != (tt.tls == "true") {
				t.Error("Checked is wrong")
			}
		})
	}
	if config, err := Config(map[string]string{"tls": "false"}); config != nil || err != nil {
		t.Errorf("%v, %v, want none", config, err)
	}
}
