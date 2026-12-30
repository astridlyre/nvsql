package postgres

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"flat9.dev/nvsql/internal/db"
)

const throwaway = "host=127.0.0.1 port=3398 user=postgres password=nvsql-test dbname=nvsql_test"

// server connects to the throwaway PostgreSQL that "just test-db" starts. Without it the
// test is skipped, or fails if NVSQL_REQUIRE_DB is set.
func server(t testing.TB) *session {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	conn, err := pgconn.Connect(ctx, throwaway)
	if refused := (*net.OpError)(nil); errors.As(err, &refused) && os.Getenv("NVSQL_REQUIRE_DB") == "" {
		t.Skipf("no test database, run: just test-db (%v)", err)
	}
	if err != nil {
		t.Fatalf("no test database, run: just test-db (%v)", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return &session{conn: conn}
}

func (s *session) first(t testing.TB, statement string, limit db.Limit) db.Result {
	t.Helper()
	result, err := db.Collect(limit, func(sink db.Sink) error {
		_, err := s.stream(context.Background(), statement, someRows, sink)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return result
}

// one returns a single value.
func (s *session) one(t testing.TB, statement string) string {
	t.Helper()
	rows := s.first(t, statement, some).Rows
	if len(rows) != 1 {
		t.Fatalf("%s: %d rows", statement, len(rows))
	}
	return rows[0][0].Text
}

var some = db.Limit{Rows: 1000, Bytes: 1 << 20}

const endless = "select a.n, b.n from generate_series(1, 1000000) a(n), generate_series(1, 1000000) b(n)"

// Stopping early must cost nobody what they did before, nor what the statement itself did.
func TestStoppingEarlyKeepsEverything(t *testing.T) {
	for name, limit := range map[string]db.Limit{"rows": some, "a few rows": {Rows: 3, Bytes: 1 << 20}, "bytes": {Rows: 1 << 30, Bytes: 100}} {
		t.Run(name, func(t *testing.T) {
			s := server(t)
			s.first(t, "create temporary table kept (n int)", some)
			s.first(t, "begin", some)
			s.first(t, "insert into kept values (0)", some)
			begin := time.Now()
			if got := s.first(t, endless, limit); !got.Truncated || len(got.Rows) == 0 || len(got.Rows) > limit.Rows {
				t.Errorf("%d rows, truncated %v", len(got.Rows), got.Truncated)
			}
			if took := time.Since(begin); took > 2*time.Second {
				t.Errorf("took %v, so it waited for the rest", took)
			}
			if status := s.conn.TxStatus(); status != 'T' {
				t.Errorf("the transaction is %q", status)
			}
			got := s.first(t, "insert into kept select generate_series(1, 5000) returning n", limit)
			if !got.Truncated {
				t.Errorf("%d rows, and no more", len(got.Rows))
			}
			s.first(t, "commit", some)
			if n := s.one(t, "select count(*) from kept"); n != "5001" {
				t.Errorf("in a transaction it kept %s rows", n)
			}
			s.first(t, "insert into kept select generate_series(1, 5000) returning n", limit)
			if n := s.one(t, "select count(*) from kept"); n != "10001" {
				t.Errorf("without one it kept %s rows", n)
			}
		})
	}
}

// Cancelling is quicker, for statements that have nothing to lose. It must stop at once too,
// and leave the next statement alone.
func TestStoppingByCancel(t *testing.T) {
	s := server(t)
	s.first(t, "create temporary table kept as select 1 as n", some)
	for i, statement := range []string{endless, "select generate_series(1, 1001)", "select generate_series(1, 20000)"} {
		for range []int{5, 50, 50}[i] {
			begin := time.Now()
			got, err := db.Collect(some, func(sink db.Sink) error {
				_, err := s.stream(context.Background(), statement, allRows, sink)
				return err
			})
			if err != nil || len(got.Rows) != some.Rows || !got.Truncated {
				t.Fatalf("%d: %d rows, truncated %v, %v", i, len(got.Rows), got.Truncated, err)
			}
			if took := time.Since(begin); took > time.Second {
				t.Fatalf("%d: took %v to stop", i, took)
			}
			if got := s.one(t, "select n from kept"); got != "1" {
				t.Fatalf("%d: then %s", i, got)
			}
		}
	}
}

// The rows come in batches, and none may be missing or come twice where these meet.
func TestBatchesAreComplete(t *testing.T) {
	s := server(t)
	for _, batch := range []uint32{allRows, 1, 7, 100, 101} {
		for _, rows := range []int{0, 1, 99, 100, 101, 700} {
			seen := 0
			_, err := s.stream(context.Background(), "select generate_series(1, "+strconv.Itoa(rows)+")", batch, db.Sink{
				Columns: func([]string) error { return nil },
				Row: func(values []db.Value) error {
					seen++
					if values[0].Text != strconv.Itoa(seen) {
						t.Fatalf("batches of %d: %s comes as number %d", batch, values[0].Text, seen)
					}
					return nil
				},
			})
			if err != nil || seen != rows {
				t.Errorf("batches of %d: %d of %d rows, %v", batch, seen, rows, err)
			}
		}
	}
}

// ctrl+c ends the statement and not the session, whenever it comes.
func TestCancelling(t *testing.T) {
	s := server(t)
	s.first(t, "create temporary table kept as select 1 as n", some)
	nothing := db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error { return nil }}
	for _, statement := range []string{endless, "select pg_sleep(20)", "select n from kept"} {
		for i := range 40 {
			batch := []uint32{allRows, someRows}[i%2]
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(time.Duration(i*i)*20*time.Microsecond, cancel)
			begin := time.Now()
			_, err := s.stream(ctx, statement, batch, nothing)
			if took := time.Since(begin); took > time.Second {
				t.Fatalf("%s: took %v to stop", statement, took)
			}
			if err != nil && !errors.Is(err, context.Canceled) || errors.Is(err, db.ErrSessionLost) {
				t.Fatalf("%s: %v", statement, err)
			}
			cancel()
			if got := s.one(t, "select n from kept"); got != "1" {
				t.Fatalf("%s: then %s", statement, got)
			}
		}
	}
}

// A cancel that comes just as a statement ends must not hit the next one.
func TestLateCancelsHitNothing(t *testing.T) {
	s := server(t)
	nothing := db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error { return nil }}
	cancelled := 0
	for i := range 600 {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(time.Duration(i%60)*10*time.Microsecond, cancel)
		_, err := s.stream(ctx, "select 1", allRows, nothing)
		if err != nil {
			cancelled++
		}
		// Long enough for a request that is still under way.
		if _, err := s.stream(context.Background(), "select pg_sleep(0.002)", allRows, nothing); err != nil {
			t.Fatalf("round %d: the next statement: %v", i, err)
		}
		cancel()
	}
	if cancelled == 0 || cancelled == 600 {
		t.Errorf("%d of 600 were cancelled, so the moment was never close", cancelled)
	}
}

// Whatever goes wrong, the next statement has to work.
func TestMistakesKeepTheSession(t *testing.T) {
	s := server(t)
	s.first(t, "create temporary table kept as select 1 as n", some)
	stop := errors.New("the disk is full")
	for _, statement := range []string{
		"selec 1", "select * from no_such_table", "", "-- nothing", "delete from kept; delete from kept",
		"copy kept from stdin", "select 1 / (3 - g) from generate_series(1, 5) g", "select 1 where $1 = 1",
	} {
		for _, batch := range []uint32{allRows, 2} {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, err := s.stream(ctx, statement, batch, db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error { return nil }})
			cancel()
			if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, db.ErrSessionLost) {
				t.Errorf("%q: %v", statement, err)
			}
			if got := s.one(t, "select n from kept"); got != "1" {
				t.Fatalf("%q: then %s", statement, got)
			}
		}
	}
	for _, sink := range []db.Sink{
		{Columns: func([]string) error { return stop }, Row: func([]db.Value) error { t.Error("a row after the end"); return nil }},
		{Columns: func([]string) error { return nil }, Row: func([]db.Value) error { return stop }},
	} {
		for _, batch := range []uint32{allRows, someRows} {
			if _, err := s.stream(context.Background(), endless, batch, sink); !errors.Is(err, stop) {
				t.Errorf("batches of %d: the sink's error is %v", batch, err)
			}
		}
	}
	if got := s.one(t, "select n from kept"); got != "1" {
		t.Fatalf("then %s", got)
	}
}
