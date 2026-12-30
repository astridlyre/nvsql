package mysql

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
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
	want[0].Does, want[1].Does, want[3].Does = []db.Work{db.StopsEarly}, []db.Work{db.Sorts}, []db.Work{db.ReadsTable}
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

func TestReadMeasuredTree(t *testing.T) {
	number := func(text string) db.Value { return db.Value{Kind: db.Number, Text: text} }
	got := readTree(`-> Sort: zb.n  (actual time=0.0213..0.0214 rows=2 loops=1)
    -> Filter: (za.n > 1)  (cost=517..540 rows=1) (actual time=858e-6..0.00211 rows=1.5e+3 loops=1000)
        -> Table scan on za  (cost=1.3 rows=3) (never executed)
`)
	want := []db.Step{step(0, "", "", "Sort: zb.n"), step(1, "1", "540", "Filter: (za.n > 1)"), step(2, "3", "1.3", "Table scan on za")}
	want[0].Measured = db.Measured{Rows: number("2"), Loops: number("1"), Millis: number("0.021")}
	want[1].Measured = db.Measured{Rows: number("1500"), Loops: number("1000"), Millis: number("2.110")}
	want[2].Measured = db.Measured{Loops: number("0")}
	want[0].Does, want[2].Does = []db.Work{db.Sorts}, []db.Work{db.ReadsTable}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// MySQL itself would take these.
func TestChangesAreNotMeasured(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, statement := range []string{
		"create temporary table measured_a (id int primary key)", "create temporary table measured_b (id int primary key)",
		"insert into measured_a values (1)", "insert into measured_b values (1)",
	} {
		if _, err := session.Run(t.Context(), statement, db.Limit{Rows: 1, Bytes: 100}); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"delete a from measured_a a join measured_b b using (id)",
		"update measured_a a join measured_b b using (id) set a.id = 7",
		"select nobody_knows_what_this_does(id) from measured_a",
		"with x as (select 1 as id) delete a from measured_a a join x using (id)",
	} {
		if steps, err := session.(db.Measurer).Measure(t.Context(), statement); err == nil || !strings.Contains(err.Error(), "may change something") {
			t.Errorf("%s: %+v, %v", statement, steps, err)
		}
	}
}

// With NO_BACKSLASH_ESCAPES the first text ends before the DELETE.
func TestBackslashesThatEscapeNothing(t *testing.T) {
	for statement, want := range map[string]bool{
		`with a as (select '\') delete from t where b <> '\'`: true,
		`with a as (select 'it\'s') select * from a`:          false,
		`with a as (select 'C:\\') select * from a`:           false,
	} {
		if got := sqltext.Changes(statement, syntax); got != want {
			t.Errorf("%s: %v", statement, got)
		}
	}
}

func TestWhatStepsDo(t *testing.T) {
	tree := `-> Limit: 3 row(s)  (cost=1 rows=3)
    -> Sort: za.n
        -> Table scan on <temporary>  (cost=4154..4410 rows=20287)
            -> Temporary table with deduplication  (cost=4154..4154 rows=20287)
                -> Table scan on za  (cost=2126 rows=20287)
    -> Nested loop semijoin  (cost=1 rows=3)
        -> Covering index scan on za using k  (cost=2126 rows=20287)
        -> Covering index lookup on zb using k (k=za.k)  (cost=1 rows=1)
    -> Table scan on x  (cost=2.5..2.5 rows=0)
        -> Union materialize with deduplication
            -> Aggregate using temporary table
                -> Filter: (a = '-> Table scan on t')
                    -> Rows fetched before execution
    -> Inner hash join (a.n = b.n)  (cost=1 rows=3)
        -> Hash
            -> Aggregate: count(0)  (cost=1 rows=1)
                -> Group aggregate: count(0)  (cost=1 rows=1)
`
	want := [][]db.Work{{db.StopsEarly}, {db.Sorts}, nil, {db.Stores}, {db.ReadsTable}, {db.FindsFirst}, {db.ReadsIndex}, nil, nil, {db.Stores}, {db.Stores}, nil, nil, nil, {db.Gathers}, {db.Gathers}, nil}
	for i, step := range readTree(tree) {
		if i >= len(want) || len(step.Does) != len(want[i]) || len(want[i]) > 0 && !reflect.DeepEqual(step.Does, want[i]) {
			t.Errorf("%s: %q", step.Text, step.Does)
		}
	}

	text := func(text string) db.Value { return db.Value{Kind: db.Text, Text: text} }
	columns := []string{"select_type", "table", "type", "Extra"}
	for _, tt := range []struct {
		row  []db.Value
		want []db.Work
	}{
		{[]db.Value{text("SIMPLE"), text("t"), text("ALL"), text("Using where; Using temporary; Using filesort")}, []db.Work{db.ReadsTable, db.Stores, db.Sorts}},
		{[]db.Value{text("SIMPLE"), text("t"), text("index"), {}}, []db.Work{db.ReadsIndex}},
		{[]db.Value{text("SIMPLE"), text("<derived2>"), text("ALL"), {}}, nil},
		{[]db.Value{text("SIMPLE"), text("t"), text("ref"), text("Using index")}, nil},
	} {
		steps := readTable(db.Result{Columns: columns, Rows: [][]db.Value{tt.row}})
		if len(steps) != 1 || len(steps[0].Does) != len(tt.want) || len(tt.want) > 0 && !reflect.DeepEqual(steps[0].Does, tt.want) {
			t.Errorf("%+v, want %q", steps, tt.want)
		}
	}
}
