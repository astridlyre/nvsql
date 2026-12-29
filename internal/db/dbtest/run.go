package dbtest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

var plenty = db.Limit{Rows: 1000, Bytes: 1 << 20}

// tester runs statements in one session.
type tester struct {
	*testing.T
	db db.Session
}

func (s Subject) session(t *testing.T) tester {
	t.Helper()
	session, err := s.Adapter.Open(timeout(t), s.Good)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return tester{t, session}
}

func (t tester) must(statement string, limit db.Limit) db.Result {
	t.Helper()
	result, err := t.db.Run(timeout(t.T), statement, limit)
	if err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return result
}

// numbers creates a temporary table, which lives as long as the session.
func (t tester) numbers() {
	t.Helper()
	t.must("create temporary table numbers (n int)", plenty)
	if got := t.must("insert into numbers values (1), (2), (3)", plenty); got.Affected != 3 || got.Columns != nil {
		t.Errorf("insert: %+v, want 3 rows affected", got)
	}
}

// alive checks that the session still has its temporary table.
func (t tester) alive() {
	t.Helper()
	want := db.Result{Columns: []string{"n"}, Rows: [][]db.Value{{{Kind: db.Number, Text: "1"}}, {{Kind: db.Number, Text: "2"}}, {{Kind: db.Number, Text: "3"}}}, Affected: db.Unknown}
	if got := t.must("select n from numbers order by n", plenty); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func (s Subject) keepsValues(t *testing.T) {
	session := s.session(t)
	for statement, want := range s.Values {
		got := session.must(statement, plenty)
		if len(got.Rows) != 1 || got.Rows[0][0] != want {
			t.Errorf("%s: %+v, want %+v", statement, got.Rows, want)
		}
	}
}

func (s Subject) keepsSession(t *testing.T) {
	session := s.session(t)
	session.numbers()
	session.alive()
	if got := session.must("update numbers set n = n + 0 where n > 5", plenty); got.Affected != 0 {
		t.Errorf("update of nothing: %+v", got)
	}
	got := session.must("select n from numbers where n > 5", plenty)
	if !reflect.DeepEqual(got.Columns, []string{"n"}) || len(got.Rows) != 0 {
		t.Errorf("no rows: %+v, want the column anyway", got)
	}
	session.must("-- a comment\nselect 1;", plenty)
}

func (s Subject) stopsAtLimits(t *testing.T) {
	session := s.session(t)
	session.numbers()
	for rows, truncated := range map[int]bool{2: true, 3: false, 4: false} {
		got := session.must("select n from numbers", db.Limit{Rows: rows, Bytes: 1 << 20})
		if len(got.Rows) != min(rows, 3) || got.Truncated != truncated {
			t.Errorf("limit %d: %d rows, truncated %v", rows, len(got.Rows), got.Truncated)
		}
	}
	for _, limit := range []db.Limit{{Rows: 10, Bytes: 1 << 20}, {Rows: 1 << 30, Bytes: 1000}} {
		begin := time.Now()
		got := session.must(s.Endless, limit)
		if !got.Truncated || len(got.Rows) == 0 || len(got.Rows) > 1000 {
			t.Errorf("%+v: %d rows, truncated %v", limit, len(got.Rows), got.Truncated)
		}
		if took := time.Since(begin); took > 2*time.Second {
			t.Errorf("%+v: took %v, so it waited for the rest", limit, took)
		}
		session.alive()
	}
}

func (s Subject) cancelsQueries(t *testing.T) {
	session := s.session(t)
	session.numbers()
	for _, wait := range []time.Duration{0, 200 * time.Millisecond} {
		ctx, cancel := context.WithCancel(t.Context())
		if wait == 0 {
			cancel()
		}
		time.AfterFunc(wait, cancel)
		begin := time.Now()
		_, err := session.db.Run(ctx, s.Slow, plenty)
		if !errors.Is(err, context.Canceled) || errors.Is(err, db.ErrSessionLost) {
			t.Errorf("after %v: error = %v", wait, err)
		}
		if took := time.Since(begin); took > wait+time.Second {
			t.Errorf("after %v: took %v to stop", wait, took)
		}
		session.alive()
	}
}

// However the timing works out, a cancel must not hit the next statement.
func (s Subject) cancelsCleanly(t *testing.T) {
	session := s.session(t)
	session.numbers()
	for i := range 60 {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Duration(i)*20*time.Microsecond, cancel)
		_, err := session.db.Run(ctx, "select n from numbers", plenty)
		if err != nil && (!errors.Is(err, context.Canceled) || errors.Is(err, db.ErrSessionLost)) {
			t.Fatalf("round %d: %v", i, err)
		}
		cancel()
		session.alive()
	}
}

func (s Subject) reportsErrors(t *testing.T) {
	session := s.session(t)
	session.numbers()
	for _, statement := range []string{
		"selec 1", "select * from no_such_table", "", "-- nothing",
		"delete from numbers; delete from numbers", // exactly one, or none at all
	} {
		_, err := session.db.Run(timeout(t), statement, plenty)
		if err == nil || strings.TrimSpace(err.Error()) == "" {
			t.Errorf("%q: error = %v", statement, err)
		}
		if errors.Is(err, db.ErrSessionLost) {
			t.Errorf("%q: lost the session: %v", statement, err)
		}
		session.alive()
	}
}
