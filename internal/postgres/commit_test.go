package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
)

// Without a transaction, PostgreSQL checks a deferred constraint once the statement is
// complete. That failure is one of the statement, and must not shift later answers.
func TestFailuresAtTheEnd(t *testing.T) {
	s, _ := inSchema(t)
	s.all(t, `create table parent (id int primary key);
		create table child (id int references parent deferrable initially deferred);
		insert into parent values (1)`)
	for i, statement := range []string{
		"insert into child values (99)",
		"insert into child select 99 from generate_series(1, 5000) returning id", // we read only some of its rows
		"insert into child values (99) returning id",
		"with gone as (delete from parent) select 7",
		"insert into child values (99)",
	} {
		result, err := s.Run(t.Context(), statement, db.Limit{Rows: 3, Bytes: 1000})
		var refusal *pgconn.PgError
		if statement[0] == 'i' && (!errors.As(err, &refusal) || refusal.Code != "23503") {
			t.Errorf("%s: %+v, %v", statement, result, err)
		}
		for next := range 3 { // each gets its own answer
			want := []string{"a", "b", "c"}[next]
			if got := s.must(t, "select '"+want+"'"); len(got.Rows) != 1 || got.Rows[0][0].Text != want {
				t.Fatalf("%d after %s: %+v, want %s", i, statement, got.Rows, want)
			}
		}
		if err := s.Ping(t.Context()); err != nil || s.status() != idling {
			t.Fatalf("after %s: %v, %c", statement, err, s.status())
		}
	}
	if got := s.must(t, "select count(*) from child").Rows[0][0].Text; got != "0" {
		t.Errorf("%s rows stayed", got)
	}
}

func TestRowsThatDoNotFit(t *testing.T) {
	for _, values := range [][][]byte{{[]byte("a"), []byte("b")}, {}} {
		if row, err := readRow(values, []uint32{25}); err == nil {
			t.Errorf("%d values for a column: %+v", len(values), row)
		}
	}
	if row, err := readRow([][]byte{nil}, []uint32{25}); err != nil || len(row) != 1 {
		t.Errorf("%+v, %v", row, err)
	}
}

// Whoever closes the session doesn't know that somebody is still looking up names.
func TestClosingWhileNamesLoad(t *testing.T) {
	var delay atomic.Int64
	s := open(t, with(good(t), "tls", "false", "port", late(t, &delay)))
	delay.Store(int64(100 * time.Millisecond))
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _, _ = s.Schema(ctx) }()
	time.Sleep(30 * time.Millisecond)
	stop()
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	<-done
	if err := s.Close(); err != nil {
		t.Errorf("again: %v", err)
	}
}

// Closing must not wait for ever for a server that says nothing any more.
func TestClosingADeadSession(t *testing.T) {
	var delay atomic.Int64
	s := open(t, with(good(t), "tls", "false", "port", late(t, &delay)))
	delay.Store(int64(20 * time.Second))
	go func() { _, _ = s.Run(context.Background(), "select 1", some) }()
	time.Sleep(50 * time.Millisecond)
	begin := time.Now()
	_ = s.Close()
	if took := time.Since(begin); took > 2*cancelTimeout+time.Second {
		t.Errorf("took %v", took)
	}
}

// A pooler such as PgBouncer refuses whoever asks for more at the start, and what we set
// later must not stay: another client may get that connection next.
func TestConnectionsSuitAPooler(t *testing.T) {
	known := []string{"user", "database", "client_encoding", "standard_conforming_strings", "application_name", "encrypted"}
	p := pretend(t, "tcp", "127.0.0.1:0", nil)
	s := open(t, p.target("false"))
	_, _ = s.names.ask(t.Context(), query{text: "select 1", columns: 1})
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.arrivals) != 2 {
		t.Fatalf("%d connections", len(p.arrivals))
	}
	for _, asked := range p.arrivals {
		for name := range asked {
			if !slices.Contains(known, name) {
				t.Errorf("%s asks for %s", asked["application_name"], name)
			}
		}
	}

	real := open(t, good(t))
	look := func() string {
		found, err := real.names.ask(t.Context(), query{text: "select concat_ws(' ', current_setting('search_path'), current_setting('transaction_read_only'), current_setting('lock_timeout'))", columns: 1})
		if err != nil || len(found) != 1 || len(found[0]) != 1 {
			t.Fatalf("%+v, %v", found, err)
		}
		return found[0][0][0]
	}
	if got := look(); got != " on 2s" {
		t.Errorf("looks things up with %q", got)
	}
	if _, err := real.names.ask(t.Context(), query{text: "create table nobody_wants (a int)"}); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("it can write: %v", err)
	}
	left, err := real.names.conn.Exec(t.Context(), "show search_path; show default_transaction_read_only; show lock_timeout").ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(left[0].Rows[0][0]) + " " + string(left[1].Rows[0][0]) + " " + string(left[2].Rows[0][0]); got != `"$user", public off 0` {
		t.Errorf("leaves %q", got)
	}
}
