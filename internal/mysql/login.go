package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"

	driver "github.com/go-sql-driver/mysql"

	"flat9.dev/nvsql/internal/db"
)

// The driver's own versions of these would send the password without encryption too, after
// asking the server for a key to hide it with. But nothing says whose key that is: whoever
// is in between can send their own.
func init() {
	driver.RegisterAuthPlugin("caching_sha2_password", func() driver.AuthPlugin { return proof{} })
	driver.RegisterAuthPlugin("sha256_password", func() driver.AuthPlugin { return whole{} })
}

// What a server says to a proof, and what one of the other kind takes for "send your key".
const (
	accepted = 3
	wantsAll = 4
	askKey   = 1
)

// proof shows first that we know the password. That is enough for a server that remembers
// it. Others want all of it.
type proof struct{}

func (proof) InitAuth(_ context.Context, challenge []byte, auth *driver.AuthContext) ([]byte, error) {
	challenge = bytes.TrimSuffix(challenge, []byte{0})
	if auth.Password() == "" {
		return nil, nil
	}
	once := sha256.Sum256([]byte(auth.Password()))
	twice := sha256.Sum256(once[:])
	mask := sha256.Sum256(append(twice[:], challenge...))
	subtle.XORBytes(mask[:], mask[:], once[:])
	return mask[:], nil
}

func (proof) ContinuationAuth(_ context.Context, answer, _ []byte, auth *driver.AuthContext) ([]byte, error) {
	switch {
	case bytes.Equal(answer, []byte{accepted}):
		return nil, nil
	case bytes.Equal(answer, []byte{wantsAll}):
		return readable(auth)
	}
	return nil, fmt.Errorf("the server's answer to the password makes no sense: %w", driver.ErrMalformPkt)
}

// whole always sends all of the password. A server can greet with this kind and then want
// another for this user, so without encryption we ask for a key, as is usual, and stop only
// when one comes.
type whole struct{}

func (whole) InitAuth(_ context.Context, _ []byte, auth *driver.AuthContext) ([]byte, error) {
	switch {
	case auth.Password() == "":
		return []byte{0}, nil
	case auth.TLS():
		return readable(auth)
	}
	return []byte{askKey}, nil
}

func (whole) ContinuationAuth(_ context.Context, _, _ []byte, auth *driver.AuthContext) ([]byte, error) {
	if auth.TLS() || auth.Password() == "" { // it had its answer
		return nil, driver.ErrMalformPkt
	}
	return nil, db.ErrPasswordExposed
}

func readable(auth *driver.AuthContext) ([]byte, error) {
	if !auth.TLS() {
		return nil, db.ErrPasswordExposed
	}
	return append([]byte(auth.Password()), 0), nil
}
