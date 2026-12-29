package sqlite

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
)

func file(path string) db.Target { return db.Target{Fields: map[string]string{"file": path}} }

func TestContract(t *testing.T) {
	dir := t.TempDir()
	good, text := filepath.Join(dir, "a b?c#d%20.db"), filepath.Join(dir, "text")
	for path, content := range map[string]string{good: "", text: "this is certainly not a database file"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(dir, "missing.db")
	dbtest.Describes(t, Adapter{})
	dbtest.Run(t, dbtest.Subject{
		Adapter: Adapter{}, Good: file(good),
		Broken:  map[string]db.Target{"missing file": file(missing), "a directory": file(dir), "not a database": file(text)},
		Filled:  "(auto_id integer primary key, n int not null default 3, at text default current_timestamp, auto_twice int generated always as (n * 2))",
		Slow:    "with recursive n(i) as (select 1 union all select i + 1 from n) select count(*) from n",
		Endless: "with recursive n(i) as (select 1 union all select i + 1 from n) select i from n",
		Values: map[string]db.Value{
			"select null":                           {},
			"select ''":                             {Kind: db.Text},
			"select 'é日👍'":                          {Kind: db.Text, Text: "é日👍"},
			"select 9007199254740993":               {Kind: db.Number, Text: "9007199254740993"},
			"select 0.1 + 0.2":                      {Kind: db.Number, Text: "0.30000000000000004"},
			"select 1.0":                            {Kind: db.Number, Text: "1.0"},
			"select x'00ff'":                        {Kind: db.Binary, Text: "\x00\xff"},
			"select cast('2024-01-02' as datetime)": {Kind: db.Number, Text: "2024"},
		},
	})
	// A typo in the config must not leave an empty database behind.
	if _, err := os.Stat(missing); err == nil {
		t.Error("opening a missing file created it")
	}
}

// Drivers like to turn these into timestamps. We show what is in the file.
func TestDateColumnsStayAsTheyAre(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := Adapter{}.Open(t.Context(), file(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	limit := db.Limit{Rows: 9, Bytes: 999}
	for _, statement := range []string{"create table t (d datetime)", "insert into t values ('2024-01-02')"} {
		if _, err := session.Run(t.Context(), statement, limit); err != nil {
			t.Fatal(err)
		}
	}
	got, err := session.Run(t.Context(), "select d from t", limit)
	if err != nil || len(got.Rows) != 1 || got.Rows[0][0] != (db.Value{Kind: db.Text, Text: "2024-01-02"}) {
		t.Errorf("got %+v, error %v", got, err)
	}
}

func TestHomeDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), "x.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := Adapter{}.Open(t.Context(), file("~/x.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = session.Close()
}

func TestIsLister(t *testing.T) {
	if _, ok := any(&session{}).(db.Lister); !ok {
		t.Error("lists nothing")
	}
	if _, ok := any(&session{}).(db.Inspector); !ok {
		t.Error("can't inspect")
	}
}

// Every phrase has to be the start of real SQL.
func TestPhrasesAreSQL(t *testing.T) {
	conn, err := driver.OpenConn(":memory:", driver.OpenReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	parse := func(sql string) error {
		stmt, _, err := conn.PrepareTransient(sql)
		if err == nil {
			return stmt.Finalize()
		}
		if strings.Contains(err.Error(), "syntax error") {
			return err
		}
		return nil // incomplete, or about names that don't exist
	}
	dbtest.Phrases(t, syntax, parse)
	dbtest.Snippets(t, syntax, parse)
}

func TestPlansAreTrees(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), file(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	steps, err := session.(db.Explainer).Explain(t.Context(), "select 1 union select 2")
	deepest := 0
	for _, step := range steps {
		deepest = max(deepest, step.Depth)
	}
	if err != nil || len(steps) < 3 || steps[0].Depth != 0 || deepest != 2 {
		t.Errorf("%v, %+v", err, steps)
	}
}

func TestWhatStepsDo(t *testing.T) {
	opened, err := Adapter{}.Open(t.Context(), file(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = opened.Close() })
	for _, statement := range []string{"create table t (id integer primary key, a int, b int)", "create index by_a on t (a)"} {
		if _, err := opened.Run(t.Context(), statement, everything); err != nil {
			t.Fatal(err)
		}
	}
	for statement, want := range map[string]string{
		"select * from t where b = 1":          "reads table",
		"select * from t as u order by b":      "reads table, sorts",
		"select b, count(*) from t group by b": "reads table, stores",
		"select distinct b from t":             "reads table, stores",
		"select a from t":                      "reads index",
		"select * from t where a = 1":          "",
		"select 1":                             "",
		"select * from json_each('[1]')":       "",
		"with recursive s(i) as (select 1 union all select i + 1 from s) select * from s":         "",
		"with x as (select a, count(*) c from t group by a) select * from x join t on t.id = x.c": "reads index",
	} {
		steps, err := opened.(db.Explainer).Explain(t.Context(), statement)
		var got []string
		for _, step := range steps {
			for _, work := range step.Does {
				got = append(got, string(work))
			}
		}
		if err != nil || strings.Join(got, ", ") != want {
			t.Errorf("%s: %q, %v, want %q\n%+v", statement, got, err, want, steps)
		}
	}
}

func TestMistakes(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), file(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, statement := range []string{"create table people (id integer primary key, name text)", "insert into people values (1, 'a')"} {
		if _, err := session.Run(t.Context(), statement, everything); err != nil {
			t.Fatal(err)
		}
	}
	dbtest.Mistakes(t, session, syntax, map[string]string{
		"«selec» 1": "syntax error",
		"select 'é',\n 1 from people whre «id» = 1": "syntax error",
		"select 1 «+»":                                 "incomplete input",
		"select «'abc»":                                "unrecognized token",
		"select «nme» from people":                     "no such column: nme",
		"select «p.nme» from people p":                 "no such column: p.nme",
		"select «nofn»(1)":                             "no such function: nofn",
		"select nope from «nope»":                      "no such table: nope",
		"insert into people (id, «nme») values (1, 2)": "no column named nme",
	})
	// This one shows only once it runs.
	_, err = session.Run(t.Context(), "insert into people values (1, 'b')", everything)
	var problem *db.MistakeError
	if !errors.As(err, &problem) || !strings.HasPrefix(problem.Mistake.Message, "UNIQUE constraint failed") {
		t.Errorf("got %v", err)
	}
}

// What the contract can't ask of every database.
func TestAboutOddTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	session, err := Adapter{}.Open(t.Context(), file(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	for _, statement := range []string{
		"create table Parent (a, b, primary key (b, a))",
		"create table child (x, y, z references gone, foreign key (x, y) references PARENT)", // no columns, other letters
		"create index part on child (x, lower(y)) where x > 0",
		"create trigger one before update of x, y on child begin select 1; end",
		"create trigger two before /* insert on */ delete on child begin select 1; end",
		"create view v as select x from child",
		"create trigger \"after\" instead of insert on v begin select 1; end",
	} {
		if _, err := session.Run(t.Context(), statement, everything); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	about := func(kind db.ObjectKind, name string) db.About {
		got, err := session.(db.Inspector).About(t.Context(), db.Object{Namespace: "main", Kind: kind, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	child := about(db.BaseTable, "child")
	if len(child.RefersTo) != 2 || child.RefersTo[0].Other.Name != "gone" || child.RefersTo[1].Other.Name != "Parent" || !slices.Equal(child.RefersTo[1].To, []string{"b", "a"}) {
		t.Errorf("refers to %+v", child.RefersTo)
	}
	if name := child.RefersTo[0].Name + child.RefersTo[1].Name; name != "" {
		t.Errorf("made up a name: %q", name)
	}
	schema, err := session.(db.Lister).Schema(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if at := slices.IndexFunc(schema.Tables, func(t db.Table) bool { return t.Name == "child" }); at < 0 || !reflect.DeepEqual(schema.Tables[at].RefersTo, child.RefersTo) {
		t.Errorf("listed as %+v", schema.Tables)
	}
	if parent := about(db.BaseTable, "Parent"); len(parent.ReferredBy) != 1 || parent.ReferredBy[0].Other.Name != "child" {
		t.Errorf("referred to by %+v", parent.ReferredBy)
	}
	if index := child.Indexes; len(index) != 1 || !slices.Equal(index[0].Columns, []string{"x", "(expression)"}) || len(index[0].Details) != 1 || !strings.Contains(index[0].Details[0], "where x > 0") {
		t.Errorf("indexes %+v", index)
	}
	var when []string
	for _, trigger := range append(child.Triggers, about(db.View, "v").Triggers...) {
		when = append(when, trigger.Object.Name+": "+trigger.When)
	}
	if want := []string{"one: before update of x, y", "two: before delete", "after: instead of insert"}; !slices.Equal(when, want) {
		t.Errorf("triggers %q, want %q", when, want)
	}
}
