package mysql

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

func step(depth int, rows, cost, text string) db.Step {
	value := func(text string) db.Value {
		if text == "" {
			return db.Value{}
		}
		return db.Value{Kind: db.Number, Text: text}
	}
	return db.Step{Depth: depth, Text: text, Rows: value(rows), Cost: value(cost)}
}

func TestReadTree(t *testing.T) {
	tree := `-> Limit: 3 row(s)
    -> Sort: d.Db, limit input to 3 row(s) per chunk  (cost=517..540 rows=1.02e+6)
        -> Filter: (t.note = 'a
  -> b
                    -> c  (cost=1 rows=2)')  (cost=0.35 rows=90.1)
            -> Table scan on t
-> Select #2 (subquery in projection; dependent)
    -> Zero rows (Impossible WHERE)  (cost=0..0 rows=0)
`
	want := []db.Step{
		step(0, "", "", "Limit: 3 row(s)"),
		step(1, "1020000", "540", "Sort: d.Db, limit input to 3 row(s) per chunk"),
		step(2, "90.1", "0.35", "Filter: (t.note = 'a   -> b                     -> c  (cost=1 rows=2)')"),
		step(3, "", "", "Table scan on t"),
		step(0, "", "", "Select #2 (subquery in projection; dependent)"),
		step(1, "0", "0", "Zero rows (Impossible WHERE)"),
	}
	got := readTree(tree)
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("step %d\ngot  %+v\nwant %+v", i, got, want)
		}
	}
}

// There is no tree for these.
func TestPlansOfChanges(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	run := func(statement string) {
		t.Helper()
		if _, err := session.Run(t.Context(), statement, db.Limit{Rows: 1, Bytes: 100}); err != nil {
			t.Fatal(err)
		}
	}
	run("create temporary table plans (id int primary key, n int, key by_n (n))")
	run("insert into plans values (1, 1), (2, 2), (3, 3), (4, 4), (5, 5)")
	for statement, want := range map[string][]string{
		"update plans set n = 3 where id = 1": {"Update plans", "Index range scan on plans using PRIMARY: Using where"},
		"delete from plans where n + 1 = 2":   {"Delete from plans", "Table scan on plans: Using where"},
		"insert into plans values (9, 9)":     {"Insert into plans"},
		"replace into plans values (9, 9)":    {"Replace into plans"},
		"delete from plans":                   {"Delete from plans", "Table scan on plans"},
		"explain select 1":                    nil,
	} {
		steps, err := session.(db.Explainer).Explain(t.Context(), statement)
		var got []string
		for _, step := range steps {
			got = append(got, step.Text)
		}
		if !reflect.DeepEqual(got, want) || (err != nil) != (want == nil) {
			t.Errorf("%s: %q, %v\nwant %q", statement, got, err, want)
		}
	}
}

// MySQL works out this subquery while it plans.
func TestSlowPlanCanBeCancelled(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	begin := time.Now()
	if _, err := session.(db.Explainer).Explain(ctx, "select * from (select sleep(20)) x"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(begin); took < 150*time.Millisecond || took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	if err := session.Ping(t.Context()); err != nil {
		t.Errorf("the session is gone: %v", err)
	}
}
