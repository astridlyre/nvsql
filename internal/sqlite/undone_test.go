package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

func fresh(t *testing.T, statements string) *session {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	opened, err := Adapter{}.Open(t.Context(), file(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	s := opened.(*session)
	for _, piece := range sqltext.Pieces(statements, syntax) {
		if _, err := s.Run(t.Context(), piece.Text, everything); err != nil {
			t.Fatalf("%s: %v", piece.Text, err)
		}
	}
	return s
}

// Stopping a change makes SQLite roll back the whole transaction. The user has to know.
func TestATransactionIsUndone(t *testing.T) {
	const endless = "with recursive n (i) as (select 1 union all select i + 1 from n) "
	for name, tt := range map[string]struct {
		before, statement string
		cancelled, undone bool
	}{
		"a change in a transaction": {"begin; insert into t values (1);", endless + "insert into t select i + 1 from n", true, true},
		"a change alone":            {"", endless + "insert into t select i from n", true, false},
		"a query in a transaction":  {"begin; insert into t values (1);", endless + "select count(*) from n", true, false},
		"a rule of the user":        {"begin; insert into t values (1);", "insert or rollback into t values (1)", false, true},
		"a mistake":                 {"begin; insert into t values (1);", "insert into t values (1)", false, false},
		"no transaction":            {"insert into t values (1);", "insert or rollback into t values (1)", false, false},
	} {
		s := fresh(t, "create table t (a int unique);"+tt.before)
		ctx, stop := context.WithCancel(t.Context())
		if tt.cancelled {
			time.AfterFunc(100*time.Millisecond, stop)
		}
		_, err := s.Run(ctx, tt.statement, everything)
		stop()
		if err == nil || errors.Is(err, context.Canceled) != tt.cancelled || errors.Is(err, db.ErrTransactionUndone) != tt.undone {
			t.Errorf("%s: %v", name, err)
		}
		if state, _ := s.Transaction(t.Context()); (state == db.OpenTransaction) != (strings.HasPrefix(tt.before, "begin") && !tt.undone) {
			t.Errorf("%s: transaction %s", name, state)
		}
	}
}

// SQLite checks this once the statement is over, also when we stop reading before that.
func TestFailuresAtTheEnd(t *testing.T) {
	s := fresh(t, `pragma foreign_keys = on; create table p (id integer primary key);
		create table c (p int references p deferrable initially deferred);`)
	for _, rows := range []int{10, 1} {
		result, err := s.Run(t.Context(), "insert into c values (1), (2), (3) returning p", db.Limit{Rows: rows, Bytes: 1000})
		if err == nil || !strings.Contains(strings.ReplaceAll(err.Error(), " ", ""), "FOREIGNKEY") {
			t.Errorf("limit %d: %+v, %v", rows, result, err)
		}
	}
	if got, err := s.Run(t.Context(), "select count(*) from c", everything); err != nil || got.Rows[0][0].Text != "0" {
		t.Errorf("%+v, %v", got, err)
	}
}

// Older ones have a hole that a crafted statement can use (CVE-2025-6965).
func TestSQLiteIsRecent(t *testing.T) {
	got, err := fresh(t, "").Run(t.Context(), "select sqlite_version() >= '3.50.2', sqlite_version()", everything)
	if err != nil || got.Rows[0][0].Text != "1" {
		t.Errorf("%+v, %v", got.Rows, err)
	}
}
