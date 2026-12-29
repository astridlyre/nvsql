package mysql

import (
	"errors"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
)

func TestMistakes(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if _, err := session.Run(t.Context(), "create temporary table people (id int primary key, name text)", db.Limit{Rows: 1, Bytes: 100}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é, 'ü' ", 30)
	dbtest.Mistakes(t, session, syntax, map[string]string{
		"«selec» 1": "syntax error",
		"select *\nfrom\n  people whre «id» = 1":                                         "syntax error",
		"select 'é', 1 «1» from people":                                                  "syntax error",
		"select 'x\ny' «1» 2,\n nme from people":                                         "syntax error",
		"select 1 «1» from people where '" + strings.ReplaceAll(long, "'", "") + "' = 1": "syntax error",
		"select 1 «1», 1 1, 1 1 from people where id = 11111111111111111111111111111111111111111111111111111111111111111111111": "syntax error",
		"select 1 «+»":             "syntax error",
		"select 1 «+» -- and more": "syntax error",
		"select «'abc»":            "syntax error",
		"select id, «from» people": "syntax error",

		"select «nme» from people":                                                "Unknown column 'nme'",
		"select «p.nme» from people p":                                            "Unknown column 'p.nme'",
		"select id as nme from people where «nme» = 1":                            "Unknown column 'nme'",
		"select id from people order by «foo»":                                    "Unknown column 'foo'",
		"select id from people group by id having «foo»":                          "Unknown column 'foo'",
		"select id from people group by «foo»":                                    "Unknown column 'foo'",
		"insert into people (id, «nme») values (1, 2)":                            "Unknown column 'nme'",
		"update people set «nme» = 2":                                             "Unknown column 'nme'",
		"select a.id from (select 1 as id) a join (select 2 as id) b on «id» = 1": "ambiguous",
		"select «nofn»(1)":                                                        "nofn does not exist",
		"call «nope»()":                                                           "nope does not exist",
		"select * from «nope»":                                                    "nope' doesn't exist",
		"select * from «nodb».t":                                                  "Unknown database 'nodb'",
		"select «x».* from people":                                                "Unknown table 'x'",
		"drop table «nope»":                                                       "Unknown table",
		"«»insert into people values (1)":                                         "Column count doesn't match value count at row 1",
		"-- why\n«»select * from people where id = (select 1 union select 2)":     "more than 1 row",
	})

	// An error of a statement within the statement is not about our text.
	for _, statement := range []string{"set @s = 'select 1 +'", "prepare s from @s"} {
		_, err = session.Run(t.Context(), statement, db.Limit{Rows: 1, Bytes: 100})
	}
	var problem *db.MistakeError
	if !errors.As(err, &problem) || !strings.Contains(err.Error(), "1064") {
		t.Errorf("got %v", err)
	}
}

func TestQuotedAt(t *testing.T) {
	for _, tt := range []struct {
		sent, quote string
		line, want  int
	}{
		{"a b\nc d", "d", 2, 6},
		{"a b\nc d", "d", 1, -1}, // about another text
		{"a b\nc d", "b", 1, 2},
		{"a b b\nb d", "b", 1, -1}, // it could be either
		{"a b b\nb d", "b", 2, 6},
		{"a é é", "é?", 1, -1},
		{"a é x", "é?", 1, 2}, // cut off within a character
		{"a", "?", 1, -1},
		{"a\n", "", 2, 2},
		{"a\n", "", 1, -1},
	} {
		if at, ok := quotedAt(tt.sent, tt.quote, tt.line); ok != (tt.want >= 0) || ok && at != tt.want {
			t.Errorf("%+v: %d, %v", tt, at, ok)
		}
	}
}
