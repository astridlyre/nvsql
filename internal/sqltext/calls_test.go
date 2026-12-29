package sqltext

import "testing"

func TestUnfamiliar(t *testing.T) {
	syntax := mysql
	syntax.Functions, syntax.Familiar = []string{"max", "coalesce"}, []string{"quarter"}
	syntax.Keywords = []string{"select", "from", "in", "values", "and", "over", "using", "as", "where", "join", "on", "with"}
	for statement, want := range map[string]string{
		"select quarter(b), max(id), COALESCE (a, 1) from t where a in (1) and (b)": "",
		"select next_id()":                                            "next_id",
		"select Next_Id ( 1 ) from t":                                 "Next_Id",
		"select shop.next_id()":                                       "shop.next_id",
		"select `max`(1)":                                             "`max`",    // in quotes it is one of the user's
		"select shop.max(1)":                                          "shop.max", // and so it is with a dot
		"select max(next_id()) from t":                                "next_id",
		"select next_id /* why */ (1)":                                "next_id",
		"select 'next_id()', `a b` from t -- f()":                     "",
		"with x (a, b) as (select 1, 2) select a from x":              "",
		"with x (a) as (select f(1)), `y` (b) as (select 1) select a": "f",
		"select * from (select 1) as r (c), (select 2) q (d)":         "",
		"select * from t join u using (id)":                           "",
		"select f(1) as x from t":                                     "f",
		"":                                                            "",
		"select f(":                                                   "f",
	} {
		if got := Unfamiliar(statement, syntax); got != want {
			t.Errorf("%s\n got %q, want %q", statement, got, want)
		}
	}
}
