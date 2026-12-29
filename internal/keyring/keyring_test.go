package keyring

import (
	"errors"
	"strings"
	"testing"

	system "github.com/zalando/go-keyring"

	"flat9.dev/nvsql/internal/db"
)

func TestStoresPasswordsPerConnection(t *testing.T) {
	system.MockInit()
	var ring Keyring
	if _, err := ring.Get("work"); !errors.Is(err, ErrMissing) {
		t.Errorf("empty keyring: error = %v, want ErrMissing", err)
	}
	for connection, password := range map[string]string{"work": "one", "other": "two\n三"} {
		if err := ring.Set(connection, db.NewSecret(password)); err != nil {
			t.Fatal(err)
		}
	}
	if err := ring.Delete("work"); err != nil {
		t.Fatal(err)
	}
	if err := ring.Delete("work"); !errors.Is(err, ErrMissing) {
		t.Errorf("deleting twice: error = %v, want ErrMissing", err)
	}
	if got, err := ring.Get("other"); err != nil || got.Reveal() != "two\n三" {
		t.Errorf("other = %q, %v", got.Reveal(), err)
	}
}

// A broken keyring is not the same as one without the password.
func TestBrokenKeyring(t *testing.T) {
	system.MockInitWithError(errors.New("no bus"))
	_, err := Keyring{}.Get("work")
	if err == nil || errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "no bus") {
		t.Errorf("error = %v", err)
	}
	if err := (Keyring{}).Set("work", db.NewSecret("hunter2")); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("Set error = %v", err)
	}
}
