// Package keyring stores connection passwords in the operating system's
// keyring.
package keyring

import (
	"errors"
	"fmt"

	system "github.com/zalando/go-keyring"

	"flat9.dev/nvsql/internal/db"
)

// service is the name nvsql's entries go by in the keyring.
const service = "nvsql"

// ErrMissing means the keyring works but holds no password for a connection.
var ErrMissing = errors.New("no password stored")

// Keyring is the operating system's keyring.
type Keyring struct{}

// Get returns the password of a connection, or ErrMissing. The keyring may ask
// the user to unlock it first, so this can take a while.
func (Keyring) Get(connection string) (db.Secret, error) {
	text, err := system.Get(service, connection)
	if err != nil {
		return db.Secret{}, explain(err)
	}
	return db.NewSecret(text), nil
}

// Set stores the password of a connection, replacing any earlier one.
func (Keyring) Set(connection string, password db.Secret) error {
	return explain(system.Set(service, connection, password.Reveal()))
}

// Delete removes the password of a connection, or returns ErrMissing.
func (Keyring) Delete(connection string) error {
	return explain(system.Delete(service, connection))
}

func explain(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, system.ErrNotFound):
		return ErrMissing
	}
	return fmt.Errorf("keyring not available: %w", err)
}
