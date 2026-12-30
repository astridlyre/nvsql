package mysql

import (
	"context"
	"errors"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// MySQL wants the whole password when it sees a user for the first time, and later only
// proof that we know it. Without encryption the driver would ask the server for a key, and
// whoever is in between could send their own.
func TestPasswordsAreNotExposed(t *testing.T) {
	good := server(t)
	opened, err := Adapter{}.Open(t.Context(), good)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	admin := opened.(*session)
	run := func(t *testing.T, statement string) {
		t.Helper()
		if _, err := admin.conn.ExecContext(context.Background(), statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, plugin := range []string{"caching_sha2_password", "sha256_password"} {
		t.Run(plugin, func(t *testing.T) {
			run(t, "drop user if exists nvsql_login")
			run(t, "create user nvsql_login identified with "+plugin+" by 'open sesame'")
			t.Cleanup(func() { run(t, "drop user if exists nvsql_login") })
			visitor := with(good, "user", "nvsql_login", "database", "")
			visitor.Password = db.NewSecret("open sesame")
			try := func(mode, password string) error {
				target := with(visitor, "tls", mode)
				target.Password = db.NewSecret(password)
				session, err := Adapter{}.Open(t.Context(), target)
				if err == nil {
					_ = session.Close()
				}
				return err
			}

			if err := try("false", "open sesame"); !errors.Is(err, db.ErrPasswordExposed) || errors.Is(err, db.ErrPasswordRejected) {
				t.Errorf("not encrypted: %v", err)
			}
			if err := try("preferred", "wrong"); !errors.Is(err, db.ErrPasswordRejected) {
				t.Errorf("a wrong password: %v", err)
			}
			if err := try("preferred", "open sesame"); err != nil {
				t.Errorf("encrypted: %v", err)
			}
			err := try("false", "open sesame")
			if plugin == "caching_sha2_password" && err != nil {
				t.Errorf("not encrypted, but the server knows the password: %v", err)
			}
			if plugin == "sha256_password" && !errors.Is(err, db.ErrPasswordExposed) {
				t.Errorf("not encrypted, again: %v", err)
			}
		})
	}
	t.Run("no password", func(t *testing.T) { // nothing to expose
		run(t, "drop user if exists nvsql_login")
		run(t, "create user nvsql_login identified with caching_sha2_password by ''")
		t.Cleanup(func() { run(t, "drop user if exists nvsql_login") })
		visitor := with(good, "user", "nvsql_login", "database", "", "tls", "false")
		visitor.Password = db.Secret{}
		session, err := Adapter{}.Open(t.Context(), visitor)
		if err != nil {
			t.Fatal(err)
		}
		_ = session.Close()
	})
}
