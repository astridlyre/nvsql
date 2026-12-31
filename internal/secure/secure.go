// Package secure decides how a connection over the network is protected. The adapters
// share it, so that `tls` means the same for each database.
package secure

import (
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/files"
)

// Fields are the settings of a connection that this package understands.
var Fields = []db.Field{
	{Name: "tls", Default: "preferred", Choices: []string{"preferred", "true", "false", "skip-verify"}},
	{Name: "tls_ca", Needs: [2]string{"tls", "true"}},
	{Name: "tls_server_name", Needs: [2]string{"tls", "true"}},
}

// What is wrong with a connection to another machine that isn't encrypted.
var (
	ErrRefused = errors.New(`this server doesn't encrypt connections. Turn on TLS there, or set tls = "preferred" if it is on this machine`)
	ErrOff     = errors.New(`tls = "false" only works for a server on this machine. Remove it, or connect through a tunnel (see "setup")`)
	ErrUnable  = errors.New(`this server doesn't encrypt connections, and it isn't on this machine. Turn on TLS there, or connect through a tunnel (see "setup")`)
)

// Config is what the settings ask for, or nil for no encryption. It reads the file with
// the certificates each time, as they are replaced now and then.
func Config(fields map[string]string) (*tls.Config, error) {
	switch fields["tls"] {
	case "false":
		return nil, nil
	case "true":
	default:
		return &tls.Config{InsecureSkipVerify: true}, nil //nolint:gosec // the sidebar says so
	}
	config := &tls.Config{ServerName: cmp.Or(fields["tls_server_name"], fields["host"])}
	if fields["tls_ca"] == "" {
		return config, nil // those of the system count
	}
	path, err := files.Resolve(fields["tls_ca"])
	if err != nil {
		return nil, fmt.Errorf("tls_ca: %w", err)
	}
	certificates, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tls_ca: %w", err)
	}
	config.RootCAs = x509.NewCertPool()
	if !config.RootCAs.AppendCertsFromPEM(certificates) {
		return nil, fmt.Errorf("tls_ca: there is no certificate in %s, or not as PEM", path)
	}
	return config, nil
}

// Checked says whether the settings make sure that nobody else pretends to be the server.
func Checked(fields map[string]string) bool { return fields["tls"] == "true" }

// Local says whether nobody can listen in between, as all of it stays on this machine. The
// name of a server proves nothing, so this takes the address we have reached.
func Local(address net.Addr) bool {
	switch address := address.(type) {
	case *net.UnixAddr:
		return true
	case *net.TCPAddr:
		return address.IP.IsLoopback()
	}
	return false
}
