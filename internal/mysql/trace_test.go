package mysql

import (
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/sqltext"
)

// The contract suite asks the server. These are texts that it is hard to make a
// server write, or that another version may.
func TestReadOrigins(t *testing.T) {
	const start = "/* select#1 */ select `d`.`o`.`x` AS `c0` from "
	for text, want := range map[string]string{
		start + "`d`.`orders` `o` limit 0":                                                        "orders.x",
		start + "`e`.`orders` `o`":                                                                "", // another database
		start + "`d`.`orders` `o` join `d`.`parts` `o`":                                           "", // which one?
		start + "`d`.`orders` `o` join `d`.`orders` `o`":                                          "orders.x ?",
		start + "((`d`.`a` join `d`.`orders` `o`) left join `d`.`b` on((`d`.`b`.`o` = 1)))":       "orders.x",
		start + "`d`.`orders` PARTITION (`p0`,`p1`) `o`":                                          "orders.x",
		start + "`d`.`orders` `o` USE INDEX (`PRIMARY`) where (`d`.`o`.`y` = ' from (`')":         "orders.x",
		"select `r`.`x` AS `c0` from (values row(1)) `r` (`x`)":                                   "",
		"select `r`.`x` AS `c0` from ((select `d`.`o`.`x` AS `x` from `d`.`o`) `r` join `d`.`b`)": "o.x",
		"select `d`.`o`.`x` AS `c0` from `d`.`o` union select 1 AS `1`":                           "",
		"select \"d\".\"o\".\"x\" AS \"c0\" from \"d\".\"o\"":                                     "o.x", // sql_mode ansi_quotes
		"select d.o.x AS c0 from d.o":                                                             "",
		"select distinct sql_no_cache `d`.`o`.`x` AS `c0` from `d`.`o`":                           "o.x",
		"select `d`.`o`.`x`": "",
		"select `d`.`o`.`x` AS `c0`,2 AS `c1` from `d`.`o`":                                                                          "", // more columns than there should be
		start + "`d`.`orders` `o` USE INDEX FOR ORDER BY (`a`) join `d`.`orders` `o` order by 1":                                     "orders.x ?",
		"select `r`.`x` AS `c0` from (select `d`.`o`.`x` AS `x` from `d`.`o`) `r` join (select `d`.`p`.`x` AS `x` from `d`.`p`) `r`": "",
		"select `r`.`x` AS `c0` from (select `d`.`o`.`x` AS `x`,`d`.`o`.`y` AS `x` from `d`.`o`) `r`":                                "",
		"select":          "",
		"":                "",
		"((((":            "",
		"select ( from `": "",
	} {
		origins := readOrigins(text, 1)
		if len(origins) != 1 {
			t.Errorf("%s: %d origins", text, len(origins))
			continue
		}
		got := strings.Trim(origins[0].Table+"."+origins[0].Column, ".")
		if got != "" && origins[0].Source == "" {
			got += " ?"
		}
		if got != want {
			t.Errorf("%s\n got %q, want %q", text, got, want)
		}
	}
}

func FuzzReadOrigins(f *testing.F) {
	f.Add("/* select#1 */ select `r`.`c0` AS `c0` from (/* select#2 */ select `d`.`o`.`x` AS `x` from `d`.`o` limit 1) `r` (`c0`) limit 0", 1)
	f.Fuzz(func(t *testing.T, text string, columns int) {
		columns = max(columns, 0) % 10
		if got := readOrigins(text, columns); len(got) != columns {
			t.Fatalf("%d origins for %d columns", len(got), columns)
		}
	})
}

// A function we don't know keeps the user from following a value, so we should
// know those that the server has.
func TestFunctionsAreFamiliar(t *testing.T) {
	session, err := Adapter{}.Open(t.Context(), server(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	result, err := session.Run(t.Context(), `with recursive c as (
		select help_category_id as id, name from mysql.help_category where name = 'Functions'
		union all select h.help_category_id, h.name from mysql.help_category h join c on h.parent_category_id = c.id)
		select lower(t.name) from c join mysql.help_topic t on t.help_category_id = c.id
		where t.name regexp '^[a-z0-9_]+$' and c.name not in ('GTID', 'Locking Functions', 'Internal Functions', 'Enterprise Encryption Functions', 'Performance Schema Functions')`, planLimit)
	if err != nil || len(result.Rows) < 200 {
		t.Fatalf("%d functions, %v", len(result.Rows), err)
	}
	left := []string{"benchmark", "load_file", "roles_graphml", "validate_password_strength", "interval", "exists", "regexp", "like", "div", "mod"}
	for _, row := range result.Rows {
		name := row[0].Text
		if got := sqltext.Against(sqltext.Repeating, "select "+name+"(1)", syntax).Calls; got != "" && !slices.Contains(left, name) {
			t.Errorf("%s is unknown", name)
		}
	}
	for _, name := range []string{"get_lock", "release_lock", "load_file", "master_pos_wait", "next_id"} {
		if sqltext.Against(sqltext.Repeating, "select "+name+"(1)", syntax).Calls == "" {
			t.Errorf("%s passes", name)
		}
	}
}
