package sqltext

import "testing"

func TestChanges(t *testing.T) {
	writing := []string{"insert", "update", "delete", "replace"}
	syntax := Syntax{
		LiveComment:  "/*!",
		Quotes:       []Quote{{Open: '\'', Close: '\'', Backslash: true}, {Open: '`', Close: '`', Names: true}},
		LineComments: []LineComment{{Start: "--"}},
		Reading: map[string][]string{
			"select": {"outfile"}, "with": writing, "explain": {"analyse"}, "explain analyze": writing, "set": {"global"}, "show": nil,
		},
		BackslashVaries: true,
	}
	for statement, want := range map[string]bool{
		"select 1": false, "SELECT * from t": false, "(select 1) union (select 2)": false,
		"-- delete it\nselect 1": false, "/* x */ show create table t": false,
		"delete from t": true, "DELETE FROM t": true, "-- select\ndelete from t": true, "/* select */ update t set a = 1": true,
		"truncate t": true, "call clean_up()": true, "something new": true, "": true, "-- nothing": true,
		"select 1 into outfile 'x'": true, "select 'outfile', `outfile`": false,
		"with a as (select 1) select * from a":                     false,
		"with a as (select 1) delete from t":                       true,
		"with a as (delete from t returning *) select * from a":    true,
		"with a as (select 1) select replace(x, 'a', 'b') from a":  false,
		"with a as (select 1) select insert (x, 1, 2, 'b') from a": false,
		"with a as (select 1) select * from t for update":          false,
		"with a as (select 1) select * from t for -- x\n update":   false,
		"explain delete from t":                                    false,
		"explain analyze delete from t":                            true,
		"explain (analyze) delete from t":                          true,
		"EXPLAIN ANALYZE select 1":                                 false,
		"set a = 1":                                                false,
		"set GLOBAL a = 1":                                         true,
		"set @@global.a = 1":                                       true,
		"select 1 /*!50000 into outfile 'x' */":                    true, // MySQL runs what is in there
		"/*! delete from t */":                                     true,
		"explain (`analyse`) delete from t":                        true, // PostgreSQL takes a name in quotes there
		"explain (a, `analyse`) delete from t":                     true,
		"explain select `analyse`, (`analyse`)":                    false,
		// Whether these end before the DELETE depends on a setting of the server.
		`with a as (select '\') delete from t where b <> '\'`: true,
		`with a as (select 'it\'s') select b from a`:          false,
	} {
		if got := Changes(statement, syntax); got != want {
			t.Errorf("%q: %v", statement, got)
		}
	}
	if !syntax.Quotes[0].Backslash {
		t.Error("changed the syntax of the adapter")
	}
	if !Changes("select 1", Syntax{}) {
		t.Error("a database that says nothing about it")
	}
}

func TestOneLine(t *testing.T) {
	syntax := Syntax{Quotes: []Quote{{Open: '\'', Close: '\''}}, LineComments: []LineComment{{Start: "--"}}}
	for statement, want := range map[string]string{
		"-- clean up\ndelete\n\tfrom t -- all\n where a = 'x  y'\n": "delete from t where a = 'x  y'",
		"a/* b */c": "a c", "": "",
	} {
		if got := OneLine(statement, syntax); got != want {
			t.Errorf("%q: %q, want %q", statement, got, want)
		}
	}
}

func TestRepeatable(t *testing.T) {
	syntax := Syntax{
		Quotes:    []Quote{{Open: '\'', Close: '\'', Backslash: true}},
		Reading:   map[string][]string{"select": {"into"}},
		Functions: []string{"max"}, BackslashVaries: true,
	}
	for statement, want := range map[string]bool{
		"select * from users":            true,
		"select ':='":                    true,
		"select a : = b":                 true, // nonsense, but no assignment
		"delete from users":              false,
		"select 1 into outfile 'x'":      false,
		"select @n := @n + 1 from users": false, // it would go on counting
		"select @n:=0":                   false,
		"select max(id) from users":      true,
		"select next_id()":               false, // someone wrote it, to do anything
		`select '\', next_id(), '\'`:     false, // the server may see a call here
		"":                               false,
	} {
		if got := Repeatable(statement, syntax); got != want {
			t.Errorf("%q: %v", statement, got)
		}
	}
}

func TestBare(t *testing.T) {
	syntax := Syntax{
		Quotes:       []Quote{{Open: '\'', Close: '\''}},
		LineComments: []LineComment{{Start: "--"}},
	}
	for statement, want := range map[string]string{
		"select 1":                      "select 1",
		"select 1 ; \n":                 "select 1",
		"select 1 -- one\n; -- two":     "select 1",
		"select 1 /* a; */ ;;":          "select 1",
		"-- first\nselect 1 -- x\n, 2;": "-- first\nselect 1 -- x\n, 2",
		"select ';'":                    "select ';'",
		"select ' ;-- '  ":              "select ' ;-- '",
		" ; ":                           "",
	} {
		if got := Bare(statement, syntax); got != want {
			t.Errorf("%q: %q, want %q", statement, got, want)
		}
	}
}
