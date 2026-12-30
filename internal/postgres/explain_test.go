package postgres

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// drawn writes a plan as text: what a step does, and its rows, in front of it.
func drawn(steps []db.Step) string {
	var text strings.Builder
	for _, step := range steps {
		does := make([]string, len(step.Does))
		for i, work := range step.Does {
			does[i] = string(work)
		}
		fmt.Fprintf(&text, "%s%s [%s]", strings.Repeat("  ", step.Depth), step.Text, strings.Join(does, ", "))
		for _, value := range []struct{ name, text string }{
			{"rows", step.Rows.Text}, {"read", step.Read.Text}, {"got", step.Measured.Rows.Text}, {"looked at", step.Measured.Read.Text},
			{"loops", step.Measured.Loops.Text}, {"ms", step.Measured.Millis.Text},
		} {
			if value.text != "" {
				fmt.Fprintf(&text, " %s %s", value.name, value.text)
			}
		}
		text.WriteByte('\n')
	}
	return text.String()
}

func TestReadPlan(t *testing.T) {
	const scan = `"Node Type": "Seq Scan", "Schema": "public", "Relation Name": "big", "Alias": "b"`
	catalog := map[relation]stored{
		{"public", "big"}:   {rows: number(200000), visible: true},
		{"other", "big"}:    {rows: db.Value{}},
		{"public", "big_g"}: {rows: number(1500), visible: true},
	}
	for _, tt := range []struct{ name, plan, want string }{
		{"a filter", `{` + scan + `, "Total Cost": 3774.00, "Plan Rows": 199, "Filter": "(b.t = 'a\n\r\tb')"}`,
			"Seq Scan on big b: filter (b.t = 'a b') [reads table] rows 199 read 200000\n"},
		{"never counted, elsewhere", `{"Node Type": "Seq Scan", "Schema": "other", "Relation Name": "big", "Alias": "big", "Plan Rows": 5}`,
			"Seq Scan on other.big [reads table] rows 5\n"},
		{"a whole index", `{"Node Type": "Index Only Scan", "Scan Direction": "Backward", "Index Name": "big_g", "Schema": "public", "Relation Name": "big", "Alias": "big", "Plan Rows": 5}`,
			"Index Only Scan Backward using big_g on big [reads index] rows 5 read 1500\n"},
		{"a part of it", `{"Node Type": "Index Scan", "Scan Direction": "Forward", "Index Name": "big_g", "Schema": "public", "Relation Name": "big", "Alias": "big", "Plan Rows": 5, "Index Cond": "(big.g = 3)", "Filter": "(big.v = 1)"}`,
			"Index Scan using big_g on big: (big.g = 3), filter (big.v = 1) [] rows 5\n"},
		{"never carried out", `{` + scan + `, "Plan Rows": 5, "Actual Rows": 0.00, "Actual Loops": 0, "Actual Total Time": 0.0}`,
			"Seq Scan on big b [reads table] rows 5 read 200000 loops 0\n"},
		{"processes", `{"Node Type": "Gather", "Plan Rows": 9, "Actual Rows": 4000, "Actual Loops": 1, "Actual Total Time": 6, "Plans": [
			{"Node Type": "Nested Loop", "Join Type": "Left", "Parent Relationship": "Outer", "Plan Rows": 9, "Actual Rows": 2000, "Actual Loops": 2, "Actual Total Time": 5, "Plans": [
				{` + scan + `, "Parallel Aware": true, "Parent Relationship": "Outer", "Plan Rows": 588, "Actual Rows": 2000.00, "Actual Loops": 2, "Actual Total Time": 2.992, "Rows Removed by Filter": 98000},
				{` + scan + `, "Parallel Aware": false, "Parent Relationship": "Inner", "Plan Rows": 1, "Actual Rows": 1.5, "Actual Loops": 4000, "Actual Total Time": 0.001},
				{"Node Type": "Result", "Parent Relationship": "InitPlan", "Subplan Name": "InitPlan 1 (returns $0)", "Plan Rows": 1, "Actual Rows": 1, "Actual Loops": 1, "Actual Total Time": 1}]}]}`,
			"Gather [] rows 9 got 4000 loops 1 ms 6\n" +
				"  Nested Loop Left Join [] rows 9 got 2000 loops 2 ms 5\n" +
				"    Parallel Seq Scan on big b [reads table, shares] rows 588 read 200000 got 2000 looked at 100000 loops 2 ms 2.992\n" +
				"    Seq Scan on big b [reads table] rows 1 read 200000 got 1.5 loops 4000 ms 2\n" +
				"    InitPlan 1 (returns $0): Result [] rows 1 got 1 loops 1 ms 1\n"},
		{"a CTE goes where its rows are taken", `{"Node Type": "Hash Join", "Join Type": "Inner", "Hash Cond": "(x.id = y.id)", "Plan Rows": 1, "Plans": [
				{"Node Type": "Limit", "Parent Relationship": "InitPlan", "Subplan Name": "CTE x", "Plan Rows": 2},
				{"Node Type": "CTE Scan", "Parent Relationship": "InitPlan", "Subplan Name": "CTE z", "CTE Name": "x", "Alias": "x_1", "Plan Rows": 6, "Actual Loops": 1, "Actual Rows": 3, "Actual Total Time": 1},
				{"Node Type": "CTE Scan", "Parent Relationship": "Outer", "CTE Name": "x", "Alias": "x", "Plan Rows": 3, "Actual Loops": 1, "Actual Rows": 3, "Actual Total Time": 9},
				{"Node Type": "Hash", "Parent Relationship": "Inner", "Plan Rows": 4, "Hash Batches": 4, "Plans": [{"Node Type": "CTE Scan", "Parent Relationship": "Outer", "CTE Name": "z", "Alias": "y", "Plan Rows": 5}]}]}`,
			"Hash Join: (x.id = y.id) [] rows 1\n" +
				"  CTE Scan on x [] rows 3 got 3 loops 1 ms 9\n" +
				"    CTE x: Limit [stops early] rows 2\n" +
				"  Hash [gathers, stores] rows 4\n" +
				"    CTE Scan on z y [] rows 5\n" +
				"      CTE z: CTE Scan on x x_1 [] rows 6 got 3 loops 1 ms 1\n"},
		{"the first step gives the rows", `{"Node Type": "Nested Loop", "Join Type": "Semi", "Plan Rows": 1, "Plans": [
				{"Node Type": "Result", "Parent Relationship": "InitPlan", "Subplan Name": "InitPlan 1", "Plan Rows": 2},
				{"Node Type": "Append", "Parent Relationship": "Outer", "Plan Rows": 3}, {"Node Type": "Unique", "Parent Relationship": "Inner", "Plan Rows": 4}]}`,
			"Nested Loop Semi Join [finds first] rows 1\n  Append [] rows 3\n  Unique [] rows 4\n  InitPlan 1: Result [] rows 2\n"},
		{"two CTEs of one name", `{"Node Type": "Append", "Plan Rows": 1, "Plans": [
				{"Node Type": "Result", "Parent Relationship": "InitPlan", "Subplan Name": "CTE x", "Plan Rows": 2},
				{"Node Type": "Unique", "Parent Relationship": "Member", "Plan Rows": 3, "Plans": [
					{"Node Type": "Limit", "Parent Relationship": "InitPlan", "Subplan Name": "CTE x", "Plan Rows": 4},
					{"Node Type": "CTE Scan", "Parent Relationship": "Outer", "CTE Name": "x", "Alias": "x", "Plan Rows": 5}]},
				{"Node Type": "CTE Scan", "Parent Relationship": "Member", "CTE Name": "x", "Alias": "x", "Plan Rows": 6}]}`,
			"Append [] rows 1\n  Unique [] rows 3\n    CTE Scan on x [] rows 5\n      CTE x: Limit [stops early] rows 4\n" +
				"  CTE Scan on x [] rows 6\n    CTE x: Result [] rows 2\n"},
		{"a CTE that nobody reads", `{"Node Type": "Result", "Plan Rows": 1, "Plans": [
				{"Node Type": "ModifyTable", "Operation": "Delete", "Parent Relationship": "InitPlan", "Subplan Name": "CTE x", "Schema": "public", "Relation Name": "big", "Alias": "big", "Plan Rows": 0}]}`,
			"Result [] rows 1\n  CTE x: Delete on big [] rows 0\n"},
		{"merging", `{"Node Type": "Merge Join", "Join Type": "Full", "Inner Unique": false, "Plan Rows": 1}`, "Merge Full Join [stops early, rereads] rows 1\n"},
		{"merging with unique rows", `{"Node Type": "Merge Join", "Join Type": "Inner", "Inner Unique": true, "Plan Rows": 1}`, "Merge Join [stops early] rows 1\n"},
		{"the first will do", `{"Node Type": "Nested Loop", "Join Type": "Anti", "Plan Rows": 1}`, "Nested Loop Anti Join [finds first] rows 1\n"},
		{"there is only one", `{"Node Type": "Nested Loop", "Join Type": "Inner", "Inner Unique": true, "Join Filter": "(a.x < b.y)", "Plan Rows": 1}`, "Nested Loop: filter (a.x < b.y) [finds first] rows 1\n"},
		{"groups", `{"Node Type": "Aggregate", "Strategy": "Hashed", "Partial Mode": "Partial", "Group Key": ["b.g", "b.v"], "Plan Rows": 1}`, "Partial HashAggregate: b.g, b.v [gathers] rows 1\n"},
		{"too many groups for the memory", `{"Node Type": "Aggregate", "Strategy": "Hashed", "Partial Mode": "Simple", "Planned Partitions": 4, "Plan Rows": 1}`, "HashAggregate [gathers, stores] rows 1\n"},
		{"groups in order", `{"Node Type": "Aggregate", "Strategy": "Sorted", "Partial Mode": "Finalize", "Plan Rows": 1}`, "Finalize GroupAggregate [] rows 1\n"},
		{"sorted in part", `{"Node Type": "Incremental Sort", "Sort Key": ["b.g", "b.v DESC"], "Presorted Key": ["b.g"], "Plan Rows": 1}`, "Incremental Sort: b.g, b.v DESC [] rows 1\n"},
		{"rows of a function", `{"Node Type": "Function Scan", "Function Name": "generate_series", "Schema": "pg_catalog", "Alias": "i", "Plan Rows": 1}`, "Function Scan on generate_series i [] rows 1\n"},
		{"an index alone", `{"Node Type": "Bitmap Index Scan", "Index Name": "big_g", "Index Cond": "(big.g = 3)", "Plan Rows": 1}`, "Bitmap Index Scan on big_g: (big.g = 3) [] rows 1\n"},
		{"unheard of", `{"Node Type": "Quantum Scan", "Plan Rows": 1, "Anything": {"goes": []}}`, "Quantum Scan [] rows 1\n"},
	} {
		nodes, err := readPlan(`[{"Plan": ` + tt.plan + `, "Triggers": []}]`)
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if got := drawn(steps(nodes, catalog)); got != tt.want {
			t.Errorf("%s:\ngot\n%swant\n%s", tt.name, got, tt.want)
		}
	}
}

// The real server, with settings that leave it no choice.
func TestPlans(t *testing.T) {
	s, _ := inSchema(t)
	s.all(t, `create table big (id int primary key, g int, v int);
		insert into big select i, i % 50, i % 1000 from generate_series(1, 20000) i;
		create table "Odd one" (id int); insert into "Odd one" select 1; create temporary table passing (id int); insert into passing select 1;
		create view seen as select * from big where v = 3; analyze big; analyze passing; analyze "Odd one";
		create table fresh (id int); insert into fresh select 1; create table "order" (id int); analyze "order";
		create rule quiet as on insert to "Odd one" do instead nothing; create rule twice as on delete to "Odd one" do also select 1;
		set max_parallel_workers_per_gather = 0; set enable_bitmapscan = off; set jit = off`)
	for _, tt := range []struct {
		sql, want string
	}{
		{"select * from big where v = 3 -- all of it", "Seq Scan on big: filter (big.v = 3) [reads table] read 20000\n"},
		{"select * from seen;", "Seq Scan on big: filter (big.v = 3) [reads table] read 20000\n"},
		{"select * from big where id = 3", "Index Scan using big_pkey on big: (big.id = 3) []\n"},
		{"select * from big order by id limit 5", "Limit [stops early]\n  Index Scan using big_pkey on big [reads index] read 20000\n"},
		{`select * from "Odd one" order by id`, "Sort: \"Odd one\".id [sorts]\n  Seq Scan on \"Odd one\" [reads table] read 1\n"},
		{"table passing", "Seq Scan on passing [reads table] read 1\n"},
		{"select count(*) from big", "Aggregate [gathers]\n  Seq Scan on big [reads table] read 20000\n"},
		{"update big set v = 1 where g = 3", "Update on big []\n  Seq Scan on big: filter (big.g = 3) [reads table] read 20000\n"},
		{"merge into big using passing p on p.id = big.id when matched then delete", ""},
		{"select * from fresh", "Seq Scan on fresh [reads table]\n"},
		{`select * from "order" "user"`, "Seq Scan on \"order\" \"user\" [reads table] read 0\n"},
		{"values (1), (2)", "Values Scan on \"*VALUES*\" []\n"},
		{"with x as materialized (select * from big) select * from x where v = 1", "CTE Scan on x: filter (x.v = 1) []\n  CTE x: Seq Scan on big [reads table] read 20000\n"},
		{`delete from "Odd one"`, ""},
	} {
		plan, err := s.Explain(t.Context(), tt.sql)
		if err != nil || len(plan) == 0 {
			t.Errorf("%s: %v, %v", tt.sql, err, plan)
			continue
		}
		for i := range plan {
			if plan[i].Rows.Kind != db.Number || plan[i].Cost.Kind != db.Number {
				t.Errorf("%s: no estimates in %+v", tt.sql, plan[i])
			}
			plan[i].Rows = db.Value{}
		}
		if got := drawn(plan); tt.want != "" && got != tt.want {
			t.Errorf("%s:\ngot\n%swant\n%s", tt.sql, got, tt.want)
		}
	}
	if plan, err := s.Explain(t.Context(), `insert into "Odd one" select 1`); err == nil && len(plan) == 0 {
		t.Error("no plan, and not a word about it")
	}
	// A mistake is where the user made it, not where it is in what we send.
	const wrong = "select 'é', nothing from big"
	_, err := s.Explain(t.Context(), wrong)
	var mistake *db.MistakeError
	if !errors.As(err, &mistake) || !mistake.Mistake.Found || mistake.Mistake.At != strings.Index(wrong, "nothing") {
		t.Errorf("a mistake: %+v", err)
	}
}

// Measuring runs what the user wrote. We refuse what says that it changes something, but a
// function doesn't say so.
func TestMeasuringChangesNothing(t *testing.T) {
	if !syntax.MeasuresSafely {
		t.Error("nobody else knows")
	}
	s, _ := inSchema(t)
	s.all(t, `create table t (n int); insert into t values (1), (2), (3); create sequence numbers; create temporary table mine (n int);
		create function sneaky() returns int language sql volatile as 'insert into t values (9) returning n';
		create function slyly() returns int language sql volatile as 'insert into mine values (9) returning n'`)
	count := func(table string) string { return s.first(t, "select count(*) from "+table, some).Rows[0][0].Text }
	for _, begin := range []string{"", "begin", "begin isolation level serializable; select * from t"} {
		if begin != "" {
			s.all(t, begin)
		}
		before := s.status()
		for _, sql := range []string{"select sneaky()", "select nextval('numbers')"} {
			if _, err := s.Measure(t.Context(), sql); err == nil || !strings.Contains(err.Error(), "read-only") {
				t.Errorf("%q: %s: %v", begin, sql, err)
			}
		}
		if _, err := s.Measure(t.Context(), "select slyly()"); err != nil { // PostgreSQL allows it, for a temporary table
			t.Error(err)
		}
		plan, err := s.Measure(t.Context(), "select * from t where n = 2;")
		if want := "Seq Scan on t: filter (t.n = 2) [reads table] got 1 looked at 3 loops 1"; err != nil || len(plan) != 1 ||
			!strings.Contains(drawn([]db.Step{{Text: plan[0].Text, Does: plan[0].Does, Measured: plan[0].Measured}}), want) {
			t.Errorf("%q: %v\n%s", begin, err, drawn(plan))
		}
		if got := s.status(); got != before {
			t.Errorf("%q: the transaction was %c, and is %c", begin, before, got)
		}
		if t1, t2 := count("t"), count("mine"); t1 != "3" || t2 != "0" {
			t.Errorf("%q: %s and %s rows", begin, t1, t2)
		}
		s.must(t, "insert into t values (4)") // the user still can
		s.must(t, "delete from t where n = 4")
		if begin != "" {
			s.must(t, "commit")
		}
	}
	s.must(t, "begin")
	_, _ = s.Run(t.Context(), "select nothing", some)
	if _, err := s.Measure(t.Context(), "select 1"); err == nil || s.status() != failed {
		t.Errorf("in a transaction that has failed: %v, %c", err, s.status())
	}
	s.must(t, "rollback")
	if !slices.Contains(measured, "select") {
		t.Error("nothing can be measured")
	}
}
