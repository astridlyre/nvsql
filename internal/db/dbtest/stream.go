package dbtest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// streams applies to adapters that can hand over a result of any size.
func (s Subject) streams(t *testing.T) {
	session := s.session(t)
	streamer, ok := session.db.(db.Streamer)
	if !ok {
		t.Skip("not a db.Streamer")
	}
	session.numbers()

	// It gives what Run gives, from the same session.
	for _, statement := range []string{"select n, n as n, 'x' as t, null as z from numbers order by n", "select n from numbers where n > 5"} {
		want := session.must(statement, plenty)
		got := db.Result{Affected: db.Unknown}
		if err := streamer.Stream(timeout(t), statement, collect(&got)); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v\n got %+v\nwant %+v", statement, err, got, want)
		}
	}

	// Rows arrive while the statement still runs, and it can be stopped.
	full := errors.New("the disk is full")
	begin, rows := time.Now(), 0
	err := streamer.Stream(timeout(t), s.Endless, db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error {
		if rows++; rows == 5000 {
			return full
		}
		return nil
	}})
	if !errors.Is(err, full) || errors.Is(err, db.ErrSessionLost) || rows != 5000 || time.Since(begin) > 3*time.Second {
		t.Errorf("a full disk: %v after %d rows and %v", err, rows, time.Since(begin))
	}
	session.alive()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rows = 0
	begin = time.Now()
	err = streamer.Stream(ctx, s.Endless, db.Sink{Columns: func([]string) error { return nil }, Row: func([]db.Value) error {
		if rows++; rows == 5000 {
			cancel()
		}
		return nil
	}})
	if !errors.Is(err, context.Canceled) || errors.Is(err, db.ErrSessionLost) || time.Since(begin) > 3*time.Second {
		t.Errorf("cancelled: %v after %v", err, time.Since(begin))
	}
	if rows != 5000 { // the database may take a moment to stop, but nobody wants them
		t.Errorf("%d rows came after it was cancelled", rows-5000)
	}
	session.alive()

	if err := streamer.Stream(timeout(t), "select * from no_such_table", collect(&db.Result{})); err == nil || errors.Is(err, db.ErrSessionLost) {
		t.Errorf("no such table: %v", err)
	}
	session.alive()
}

func collect(result *db.Result) db.Sink {
	return db.Sink{
		Columns: func(names []string) error { result.Columns = slices.Clone(names); return nil },
		Row:     func(values []db.Value) error { result.Rows = append(result.Rows, values); return nil },
	}
}

// counts applies to adapters that can count the rows of a result.
func (s Subject) counts(t *testing.T) {
	session := s.session(t)
	counter, ok := session.db.(db.Counter)
	if !ok {
		t.Skip("not a db.Counter")
	}
	session.numbers()
	for statement, want := range map[string]struct{ columns, rows int }{
		"select n from numbers":                                                  {1, 3},
		"select * from numbers order by n desc limit 2":                          {1, 2},
		"select n, n, n + 1, n + 1 from numbers ; -- all of them; ok":            {4, 3}, // names twice, as a join has them
		"with some as (select n from numbers where n > 1) select n, n from some": {2, 2},
		"select n from numbers union all select 7":                               {1, 4},
		"select n from numbers where n > 5":                                      {1, 0},
	} {
		if got, err := counter.Count(timeout(t), statement, want.columns); err != nil || got != want.rows {
			t.Errorf("%s: %d, %v; want %d", statement, got, err, want.rows)
		}
	}
	session.alive()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := counter.Count(ctx, s.Endless+" limit 1000000000", 1); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, db.ErrSessionLost) || time.Since(begin) > 2*time.Second {
		t.Errorf("out of time: %v after %v", err, time.Since(begin))
	}
	session.alive()
	if _, err := counter.Count(timeout(t), "select 1) as x; drop table numbers; -- ", 1); err == nil {
		t.Error("counted two statements")
	}
	session.alive()
}
