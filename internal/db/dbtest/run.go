package dbtest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var plenty = db.Limit{Rows: 1000, Bytes: 1 << 20}

// tester runs statements in one session.
type tester struct {
	*testing.T
	db     db.Session
	syntax sqltext.Syntax
}

func (s Subject) session(t *testing.T) tester {
	t.Helper()
	session, err := s.Adapter.Open(timeout(t), s.Good)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return tester{t, session, s.Adapter.Describe().Syntax}
}

func (t tester) must(statement string, limit db.Limit) db.Result {
	t.Helper()
	result, err := t.db.Run(timeout(t.T), statement, limit)
	if err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return result
}

// all runs every statement of a text.
func (t tester) all(text string) {
	t.Helper()
	for _, piece := range sqltext.Pieces(text, t.syntax) {
		t.must(piece.Text, plenty)
	}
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

// listsSchema applies to adapters that can tell what a database contains.
func (s Subject) listsSchema(t *testing.T) {
	session := s.session(t)
	lister, ok := session.db.(db.Lister)
	if !ok {
		t.Skip("lists nothing")
	}
	// Other test runs may share the database.
	name := fmt.Sprintf("Contract %d", time.Now().UnixNano())
	view := strings.ReplaceAll(name, " ", "_") + "_view"
	syntax := s.Adapter.Describe().Syntax
	quoted := syntax.Quoted(name)
	session.must("create table "+quoted+" (id int, "+syntax.Quoted("odd `\"name")+" varchar(20))", plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table "+quoted, plenty) })
	session.must("create view "+view+" as select id from "+quoted, plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop view "+view, plenty) })

	// A slow query must not hold it up.
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = session.db.Run(ctx, s.Slow, plenty) }()
	stop := func() { cancel(); <-ended }
	defer stop()
	time.Sleep(100 * time.Millisecond)
	begin := time.Now()
	schema, err := lister.Schema(timeout(t))
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("took %v", took)
	}

	found := map[string]db.Table{}
	for _, table := range schema.Tables {
		if table.Namespace == schema.Current {
			found[strings.ToLower(table.Name)] = table
		}
	}
	for _, table := range schema.Tables {
		if table.Namespace != schema.Current && schema.Others == "" {
			t.Fatalf("%s is elsewhere, but there is no heading for that", table.Name)
		}
	}
	table, columns := found[strings.ToLower(name)], []string(nil)
	for _, column := range table.Columns {
		columns = append(columns, column.Name)
		if column.Type == "" || column.Type != strings.ToLower(column.Type) {
			t.Errorf("type of %s is %q", column.Name, column.Type)
		}
	}
	stop()
	// Whatever is listed can be looked into, also under an awkward name.
	session.must("insert into "+quoted+" values (7, 'x')", plenty)
	for _, listed := range []db.Table{table, found[strings.ToLower(view)]} {
		statement := s.Adapter.Describe().Syntax.Browsing(listed.Namespace, listed.Name)
		if sqltext.Changes(statement, s.Adapter.Describe().Syntax) || !sqltext.Repeatable(statement, s.Adapter.Describe().Syntax) {
			t.Errorf("%q should only read", statement)
		}
		result, err := session.db.Run(timeout(t), statement, plenty)
		if err != nil || len(result.Rows) != 1 || len(result.Columns) != len(listed.Columns) || result.Rows[0][0].Text != "7" {
			t.Errorf("%q: %+v, %v", statement, result, err)
		}
	}
	if table.View || !reflect.DeepEqual(columns, []string{"id", "odd `\"name"}) {
		t.Errorf("table: %+v", table)
	}
	if got := found[strings.ToLower(view)]; !got.View || len(got.Columns) != 1 {
		t.Errorf("view: %+v", got)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := lister.Schema(cancelled); err == nil {
		t.Error("Schema ignores a cancelled context")
	}
}

// knowsFilledColumns applies to adapters that list columns. Those with names that
// start with "auto" get their value from the database.
func (s Subject) knowsFilledColumns(t *testing.T) {
	session := s.session(t)
	lister, ok := session.db.(db.Lister)
	if !ok || s.Filled == "" {
		t.Skip("lists nothing")
	}
	name := fmt.Sprintf("contract_filled_%d", time.Now().UnixNano())
	session.must("create table "+name+" "+s.Filled, plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table "+name, plenty) })
	schema, err := lister.Schema(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(schema.Tables, func(table db.Table) bool { return table.Name == name })
	if at < 0 || len(schema.Tables[at].Columns) < 3 {
		t.Fatalf("the table or its columns are missing: %d", at)
	}
	for _, column := range schema.Tables[at].Columns {
		if column.Filled != strings.HasPrefix(column.Name, "auto") {
			t.Errorf("%s: filled = %v", column.Name, column.Filled)
		}
	}
}

// explains applies to adapters that can show a plan.
func (s Subject) explains(t *testing.T) {
	session := s.session(t)
	explained := s.Adapter.Describe().Syntax.Explained
	explainer, ok := session.db.(db.Explainer)
	if !ok {
		if len(explained) > 0 {
			t.Error("says that it can explain, but it can't")
		}
		t.Skip("can't explain")
	}
	// Only this session can see the table.
	session.must("create temporary table nvsql_plans (id integer not null primary key, n integer)", plenty)
	session.must("insert into nvsql_plans values (1, 1), (2, 2), (3, 3)", plenty)
	for word, statement := range map[string]string{
		"select":  "select * from nvsql_plans where n = 2 order by n",
		"with":    "with x as (select 1 as a) select * from nvsql_plans, x where nvsql_plans.n = x.a",
		"update":  "-- with a comment\nupdate nvsql_plans set n = 7 where n > 1",
		"delete":  "delete from nvsql_plans where n = 2",
		"insert":  "insert into nvsql_plans select 4, 4",
		"replace": "replace into nvsql_plans select 1, 5",
		"values":  "",
		"table":   "table nvsql_plans",
	} {
		if statement == "" || !slices.Contains(explained, word) {
			continue
		}
		steps, err := explainer.Explain(timeout(t), statement)
		if err != nil || len(steps) == 0 {
			t.Errorf("%s: %v, %+v", word, err, steps)
			continue
		}
		depth, named := -1, false
		for _, step := range steps {
			if step.Depth < 0 || step.Depth > depth+1 || step.Text == "" || strings.ContainsAny(step.Text, "\n\r") {
				t.Errorf("%s: step %+v after depth %d", word, step, depth)
			}
			for _, value := range []db.Value{step.Rows, step.Cost} {
				if _, err := strconv.ParseFloat(value.Text, 64); value.Kind != db.Null && (value.Kind != db.Number || err != nil) {
					t.Errorf("%s: %+v is no number", word, value)
				}
			}
			depth, named = step.Depth, named || strings.Contains(step.Text, "nvsql_plans")
		}
		if !named && word != "insert" && word != "replace" {
			t.Errorf("%s: no step names the table: %+v", word, steps)
		}
	}
	for _, word := range []string{"select", "update", "delete"} {
		if !slices.Contains(explained, word) {
			t.Errorf("can't explain %s", word)
		}
	}
	if got := session.must("select sum(n) from nvsql_plans", plenty); got.Rows[0][0].Text != "6" {
		t.Errorf("explaining changed something: the sum is %+v", got.Rows[0][0])
	}
	// Explaining is not running.
	begin := time.Now()
	if _, err := explainer.Explain(timeout(t), s.Slow); err != nil || time.Since(begin) > 2*time.Second {
		t.Errorf("a slow query: %v after %v", err, time.Since(begin))
	}
	if _, err := explainer.Explain(timeout(t), "select * from nvsql_no_such_table"); err == nil || errors.Is(err, db.ErrSessionLost) {
		t.Errorf("a mistake: %v", err)
	}
	if _, err := explainer.Explain(timeout(t), "delete from nvsql_plans; delete from nvsql_plans"); err == nil {
		t.Error("two statements at once were accepted")
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := explainer.Explain(cancelled, "select 1"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	session.must("select n from nvsql_plans", plenty) // still the same session
}

// measures applies to adapters that can run a statement to see how that goes.
func (s Subject) measures(t *testing.T) {
	session := s.session(t)
	measured := s.Adapter.Describe().Syntax.Measured
	measurer, ok := session.db.(db.Measurer)
	if ok != (len(measured) > 0) {
		t.Errorf("can measure: %v, but says %q", ok, measured)
	}
	if !ok {
		t.Skip("can't measure")
	}
	session.must("create temporary table nvsql_measured (id integer not null primary key, n integer)", plenty)
	session.must("insert into nvsql_measured values (1, 1), (2, 2), (3, 3)", plenty)
	steps, err := measurer.Measure(timeout(t), "select * from nvsql_measured where n < 3")
	if err != nil || len(steps) == 0 {
		t.Fatalf("%v, %+v", err, steps)
	}
	if got := steps[0].Measured; got.Rows.Text != "2" || got.Loops.Text != "1" || got.Millis.Kind != db.Number {
		t.Errorf("first step: %+v", steps[0])
	}
	if !slices.ContainsFunc(steps, func(step db.Step) bool { // two of three rows, but it had to read them all
		read := step.Measured.Read
		if read.Kind == db.Null {
			read = step.Measured.Rows
		}
		return slices.Contains(step.Does, db.ReadsTable) && read.Text == "3"
	}) {
		t.Errorf("no step has read the whole table: %+v", steps)
	}
	for _, change := range []string{"delete from nvsql_measured", "update nvsql_measured set n = 0", "with x as (select 1) delete from nvsql_measured"} {
		if _, err := measurer.Measure(timeout(t), change); err == nil {
			t.Errorf("accepted %q", change)
		}
	}
	if got := session.must("select sum(n) from nvsql_measured", plenty); got.Rows[0][0].Text != "6" {
		t.Errorf("measuring changed something: the sum is %+v", got.Rows[0][0])
	}

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	begin := time.Now()
	if _, err := measurer.Measure(ctx, s.Endless); !errors.Is(err, context.Canceled) || time.Since(begin) > 5*time.Second {
		t.Errorf("cancelled: %v after %v", err, time.Since(begin))
	}
	session.must("select n from nvsql_measured", plenty) // still the same session
}

// inspectsTables applies to adapters that can say more about a table.
func (s Subject) inspectsTables(t *testing.T) {
	session := s.session(t)
	inspector, ok := session.db.(db.Inspector)
	if !ok {
		t.Skip("can't inspect")
	}
	lister, ok := session.db.(db.Lister)
	if !ok {
		t.Fatal("nobody can ask about tables without knowing them")
	}
	name := fmt.Sprintf("odd `'\" name %d", time.Now().UnixNano())
	quoted := s.Adapter.Describe().Syntax.Quoted(name)
	view := fmt.Sprintf("inspected_%d", time.Now().UnixNano())
	session.must("create table "+quoted+" (id integer not null primary key, a varchar(20), b integer, c varchar(30) unique)", plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table if exists "+quoted, plenty) })
	session.must("create index "+view+"_ba on "+quoted+" (b desc, a)", plenty)
	session.must("create view "+view+" as select id from "+quoted, plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop view if exists "+view, plenty) })

	find := func(name string) db.Table {
		schema, err := lister.Schema(timeout(t))
		if err != nil {
			t.Fatalf("Schema: %v", err)
		}
		for _, table := range schema.Tables {
			if table.Namespace == schema.Current && strings.EqualFold(table.Name, name) {
				return table
			}
		}
		t.Fatalf("%s is not listed", name)
		return db.Table{}
	}
	table := find(name)
	before := table.Columns

	// A slow query must not hold it up.
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); _, _ = session.db.Run(ctx, s.Slow, plenty) }()
	stop := func() { cancel(); <-ended }
	defer stop()
	time.Sleep(100 * time.Millisecond)
	begin := time.Now()

	about, err := inspector.About(timeout(t), table.Object())
	if err != nil {
		t.Fatalf("About: %v", err)
	}
	ordered, unique := false, 0
	for _, index := range about.Indexes {
		ordered = ordered || index.Name == view+"_ba" && slices.Equal(index.Columns, []string{"b desc", "a"}) && !slices.Contains(index.Details, "unique")
		if slices.Equal(index.Columns, []string{"c"}) && slices.Contains(index.Details, "unique") {
			unique++
		}
	}
	if !ordered || unique != 1 {
		t.Errorf("indexes: %+v", about.Indexes)
	}
	if of, err := inspector.About(timeout(t), find(view).Object()); err != nil || !reflect.DeepEqual(of, db.About{}) {
		t.Errorf("about a view: %+v, %v", of, err)
	}

	definition, err := inspector.Definition(timeout(t), table.Object())
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	viewDefinition, err := inspector.Definition(timeout(t), find(view).Object())
	if err != nil || !strings.Contains(strings.ToLower(viewDefinition), "view") {
		t.Errorf("definition of a view: %q, %v", viewDefinition, err)
	}
	if took := time.Since(begin); took > 2*time.Second {
		t.Errorf("took %v", took)
	}
	stop()

	// The proof of a definition is that it makes the same table again.
	session.must("drop view "+view, plenty)
	session.must("drop table "+quoted, plenty)
	if _, err := inspector.Definition(timeout(t), table.Object()); err == nil {
		t.Error("a table that is gone has a definition")
	}
	session.all(definition)
	if again := find(name); !reflect.DeepEqual(again.Columns, before) {
		t.Errorf("made %+v out of %+v with\n%s", again.Columns, before, definition)
	}
	cancelled, now := context.WithCancel(t.Context())
	now()
	if _, err := inspector.Definition(cancelled, table.Object()); err == nil {
		t.Error("Definition ignores a cancelled context")
	}
	if _, err := inspector.About(cancelled, table.Object()); err == nil {
		t.Error("About ignores a cancelled context")
	}
}

// routine names a function or a procedure as a list does.
func (s Subject) routine(object db.Object) db.Object {
	if object.Kind == db.Function || object.Kind == db.Procedure {
		object.Name += s.Arguments
	}
	return object
}

// findsObjects applies to databases with more than tables.
func (s Subject) findsObjects(t *testing.T) {
	session := s.session(t)
	lister, ok := session.db.(db.Lister)
	if !ok || len(s.Objects) == 0 {
		t.Skip("has no others")
	}
	inspector, ok := session.db.(db.Inspector)
	if !ok {
		t.Fatal("lists things without a definition")
	}
	listed := func(object db.Object) bool {
		t.Helper()
		schema, err := lister.Schema(timeout(t))
		if err != nil {
			t.Fatalf("Schema: %v", err)
		}
		object.Namespace = schema.Current
		return slices.Contains(schema.Objects, object)
	}
	schema, err := lister.Schema(timeout(t))
	if err != nil {
		t.Fatalf("Schema: %v", err)
	}
	// All of them have one name, so mixing up the kinds would show.
	name := fmt.Sprintf("odd `'\" name %d", time.Now().UnixNano())
	quoted := s.Adapter.Describe().Syntax.Quoted(name)
	syntax := s.Adapter.Describe().Syntax
	for kind, create := range s.Objects {
		t.Cleanup(func() {
			_, _ = session.db.Run(context.Background(), "drop "+string(kind)+" if exists "+quoted, plenty)
		})
		object := s.routine(db.Object{Namespace: schema.Current, Kind: kind, Name: name})
		statement := fmt.Sprintf(create, quoted)
		if !slices.Contains(syntax.Reshaping, sqltext.FirstWord(statement, syntax)) {
			t.Errorf("%s: creating one isn't listed as a change", kind)
		}
		if listed(object) {
			t.Errorf("%s: listed before it is there", kind)
		}
		session.must(statement, plenty)
		if !listed(object) {
			t.Errorf("%s: not listed", kind)
		}
	}
	for kind := range s.Objects {
		object := s.routine(db.Object{Namespace: schema.Current, Kind: kind, Name: name})
		definition, err := inspector.Definition(timeout(t), object)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		session.must("drop "+string(kind)+" "+quoted, plenty)
		if _, err := inspector.Definition(timeout(t), object); err == nil || listed(object) {
			t.Errorf("%s: still there after dropping it", kind)
		}
		session.all(definition) // which proves it
		if again, err := inspector.Definition(timeout(t), object); err != nil || again != definition {
			t.Errorf("%s: made\n%s\nout of\n%s\n%v", kind, again, definition, err)
		}
	}
}

// knowsWhatChangesSchema checks that whenever the names change, the adapter
// lists the statement as one that does that. Otherwise nobody would look again.
func (s Subject) knowsWhatChangesSchema(t *testing.T) {
	session := s.session(t)
	lister, ok := session.db.(db.Lister)
	if !ok {
		t.Skip("lists nothing")
	}
	name := fmt.Sprintf("reshaped_%d", time.Now().UnixNano())
	ours := func() []db.Table {
		schema, err := lister.Schema(timeout(t))
		if err != nil {
			t.Fatalf("Schema: %v", err)
		}
		return slices.DeleteFunc(schema.Tables, func(table db.Table) bool { return !strings.HasPrefix(table.Name, name) })
	}
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table if exists "+name, plenty) })

	syntax, changes := s.Adapter.Describe().Syntax, 0
	before := ours()
	for _, statement := range []string{
		"begin", "create table " + name + " (a int)", "commit",
		"begin", "alter table " + name + " add column b int", "end", "commit",
		"alter table " + name + " rename to " + name + "_b", "drop table " + name + "_b",
	} {
		_, _ = session.db.Run(timeout(t), statement, plenty) // not every database knows them all
		after := ours()
		if !reflect.DeepEqual(before, after) {
			changes++
			if !slices.Contains(syntax.Reshaping, sqltext.FirstWord(statement, syntax)) {
				t.Errorf("%q changed the names, but isn't listed", statement)
			}
		}
		before = after
	}
	if changes != 4 || len(before) != 0 {
		t.Errorf("saw %d changes and %v at the end", changes, before)
	}
}

// queues checks that a session copes with several calls at once: the app avoids that,
// but a late one must not cost the connection.
func (s Subject) queues(t *testing.T) {
	session := s.session(t)
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			for range 20 {
				if result, err := session.db.Run(timeout(t), fmt.Sprintf("select %d union all select %d", i, i), plenty); err != nil || len(result.Rows) != 2 || result.Rows[1][0].Text != fmt.Sprint(i) {
					t.Errorf("%d: %+v, %v", i, result.Rows, err)
					return
				}
				if err := session.db.Ping(timeout(t)); err != nil {
					t.Error(err)
					return
				}
			}
		})
		if transactor, ok := session.db.(db.Transactor); ok {
			all.Go(func() {
				for range 20 {
					if got, err := transactor.Transaction(timeout(t)); err != nil || got != db.NoTransaction {
						t.Errorf("transaction %q, %v", got, err)
						return
					}
				}
			})
		}
	}
	all.Wait()
}

// knowsWhatChanges checks that the adapter calls no statement harmless that
// changes the data, and that nobody is bothered about the common ones.
func (s Subject) knowsWhatChanges(t *testing.T) {
	session := s.session(t)
	syntax := s.Adapter.Describe().Syntax
	name := fmt.Sprintf("changed_%d", time.Now().UnixNano())
	session.must("create table "+name+" (a int primary key, b int)", plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table if exists "+name, plenty) })
	contents := func() string { return fmt.Sprint(session.must("select * from "+name+" order by a", plenty).Rows) }

	changed := 0
	for _, statement := range []string{
		"insert into NAME values (1, 1), (2, 2), (3, 3), (4, 4), (5, 5), (6, 6)",
		"update NAME set b = 10 where a = 1",
		"replace into NAME values (2, 20)",
		"with x as (select 3 as n) update NAME set b = 30 where a in (select n from x)",
		"with x as (select 4 as n) delete from NAME where a in (select n from x)",
		"with x as (select 7 as n) insert into NAME select n, n from x",
		"insert into NAME with x as (select 8 as n) select n, n from x",
		"explain analyze update NAME set b = 50 where a = 5",
		"explain analyze delete t from NAME t join (select 5 as n) x on t.a = x.n",
		"explain delete from NAME", "explain update NAME set b = 0",
		"delete from NAME where a = 6", "truncate NAME", "delete from NAME",
	} {
		statement = strings.ReplaceAll(statement, "NAME", name)
		before := contents()
		_, err := session.db.Run(timeout(t), statement, plenty) // not every database knows them all
		if contents() == before {
			t.Logf("changed nothing: %s (%v)", statement, err)
			continue
		}
		changed++
		if !sqltext.Changes(statement, syntax) {
			t.Errorf("changed the data, but counts as harmless: %s", statement)
		}
	}
	if changed < 6 {
		t.Errorf("only %d statements changed anything", changed)
	}
	for _, statement := range []string{
		"select * from " + name, "with x as (select 1 as n) select replace('1', '1', '2') from x", "explain select 1",
		"explain delete from " + name, "begin", "commit",
	} {
		session.must(statement, plenty)
		if sqltext.Changes(statement, syntax) {
			t.Errorf("asks for no reason: %s", statement)
		}
	}
}
