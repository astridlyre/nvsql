package dbtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// knowsTransactions applies to adapters that can tell whether one is open.
func (s Subject) knowsTransactions(t *testing.T) {
	session := s.session(t)
	transactor, ok := session.db.(db.Transactor)
	if !ok {
		t.Skip("can't tell")
	}
	open := func(after string, want bool) {
		t.Helper()
		if got, err := transactor.InTransaction(timeout(t)); err != nil || got != want {
			t.Errorf("after %s: %v, %v, want %v", after, got, err, want)
		}
	}
	open("connecting", false)
	session.numbers()
	open("a change of its own", false)
	for _, end := range []string{"commit", "rollback"} {
		session.must("begin", plenty)
		open("begin", true)
		session.must("insert into numbers values (4)", plenty)
		session.must("delete from numbers where n = 4", plenty)
		open("a change", true)
		if _, err := session.db.Run(timeout(t), "select * from nvsql_no_such_table", plenty); err == nil {
			t.Error("a mistake went through")
		}
		open("a mistake", true)
		session.must(end, plenty)
		open(end, false)
	}

	// Stopping a statement keeps the transaction, whether it ran or gave rows.
	session.must("begin", plenty)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := session.db.Run(ctx, s.Slow, plenty); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("stopped: %v", err)
	}
	open("a cancelled query", true)
	session.must(s.Endless, db.Limit{Rows: 5, Bytes: 1 << 20})
	open("rows left unread", true)
	session.must("rollback", plenty)
	open("rollback", false)
	session.alive()
}
