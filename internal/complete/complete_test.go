package complete

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var (
	syntax = sqltext.Syntax{
		Quotes:       []sqltext.Quote{{Open: '\'', Close: '\'', Backslash: true}, {Open: '`', Close: '`', Names: true}},
		LineComments: []sqltext.LineComment{{Start: "--"}},
		Keywords:     []string{"select", "set", "from", "where", "order", "group", "left", "limit", "and", "is", "null"},
		Functions:    []string{"count", "coalesce", "sum"},
	}
	columns = func(names ...string) []db.Column {
		var list []db.Column
		for _, name := range names {
			list = append(list, db.Column{Name: name, Type: "int"})
		}
		return list
	}
	schema = db.Schema{Current: "shop", Tables: []db.Table{
		{Namespace: "shop", Name: "users", Columns: columns("id", "name", "created_at")},
		{Namespace: "shop", Name: "orders", Columns: columns("id", "user_id", "total")},
		{Namespace: "shop", Name: "order", Columns: columns("group", "odd name", "ti`ck")},
		{Namespace: "shop", Name: "user_stats", View: true, Columns: columns("user_id", "visits")},
		{Namespace: "logs", Name: "events", Columns: columns("at", "message")},
	}}
)

// In the texts, | marks the cursor. The wants are what gets inserted, in order.
func TestAt(t *testing.T) {
	const tables = "users orders `order` user_stats logs"
	tests := []struct{ name, text, want string }{
		{"tables after from", "select * from |", tables},
		{"tables by their first letters", "select * from us|", "users user_stats"},
		{"whatever the case", "SELECT * FROM US|", "users user_stats"},
		{"tables after join", "select * from users u left join o|", "orders `order`"},
		{"tables after a comma", "select * from users u, o|", "orders `order`"},
		{"tables after a comma behind a join", "select * from users u join orders o on u.id = o.id, us|", "users user_stats"},
		{"tables to update", "update u|", "users user_stats"},
		{"tables to insert into", "insert into o|", "orders `order`"},
		{"tables to delete from", "delete from o|", "orders `order`"},
		{"tables to alter", "alter table us|", "users user_stats"},
		{"tables to drop", "drop table if exists us|", "users user_stats"},
		{"tables to describe", "describe us|", "users user_stats"},
		{"tables in a subquery", "select * from (select * from us|) x", "users user_stats"},
		{"tables on the next line", "select *\nfrom\n  us|", "users user_stats"},
		{"databases to use", "use |", "shop logs"},

		{"columns of the only table", "select | from users", "id name created_at users"},
		{"columns while the rest is missing", "select * from users where |", "id name created_at users"},
		{"columns by their first letters", "select c| from users", "created_at count coalesce"},
		{"columns after an alias", "select u.| from users u", "id name created_at"},
		{"columns after as", "select u.n| from users as u", "name"},
		{"columns after a table name", "select orders.t| from users, orders", "total"},
		{"columns of the second table", "select * from users u join orders o on o.|", "id user_id total"},
		{"both tables have it", "select i| from users u join orders o", "u.id o.id is"},
		{"both have it, without aliases", "select i| from users join orders", "users.id orders.id is"},
		{"only one has it", "select t| from users u join orders o", "total"},
		{"columns to set", "update users set n|", "name null"},
		{"columns to insert", "insert into orders (t|", "total"},
		{"columns to insert, the second", "insert into orders (id, us|", "user_id"},
		{"columns to update on a conflict", "insert into orders (id) values (1) on duplicate key update to|", "total"},
		{"a variable", "select @na| from users", ""},
		{"columns in order by", "select * from orders order by to|", "total"},
		{"columns in a function", "select sum(to|) from orders", "total"},
		{"columns of a view", "select v| from user_stats", "visits"},
		{"columns before from is typed", "select tot|", "total"},
		{"only of this database", "select mess|", ""},
		{"a list of columns", "select * from users order by id, n|", "name null"},
		{"nothing typed and no table", "select |", ""},
		{"columns of a table without from", "select users.n|", "name"},
		{"aliases", "select us| from users usr, orders", "user_id usr"},
		{"alias unknown", "select x.| from users u", ""},
		{"alias of a subquery", "select x.| from (select 1) x", ""},
		{"table after a subquery", "select * from (select 1) x, us|", "users user_stats"},
		{"an alias hides a table", "select orders.| from users orders", "id name created_at"},

		{"with", "with recent as (select * from orders) select * from re|", "recent"},
		{"with, and its columns", "with recent (a, b) as (select 1, 2) select recent.| from recent", "a b"},
		{"several with", "with a1 as (select 1), a2 as (select 2) select * from a|", "a1 a2"},

		{"tables of another database", "select * from logs.|", "events"},
		{"columns of another database", "select | from logs.events", "at message events"},
		{"columns through the database", "select logs.events.| from logs.events", "at message"},

		{"quotes where needed", "select | from `order`", "`group` `odd name` `ti``ck` `order`"},
		{"inside quotes", "select `od| from `order`", "`odd name`"},
		{"inside closed quotes", "select `od|` from `order`", "`odd name"},
		{"after closed quotes", "select `n`| from users", ""},
		{"quoted alias", "select `u`.n| from users `u`", "name"},
		{"quoted after a dot", "select u.`n| from users u", "`name`"},
		{"quoted database", "select * from `logs`.`e|", "`events`"},

		{"keywords at the start", "se|", "select set"},
		{"keywords in capitals", "SELECT * FROM users WHERE name = 1 OR|", "ORDER"},
		{"functions in capitals", "SELECT CO| FROM users", "COUNT COALESCE"},
		{"keywords after a table", "select * from users w|", "where"},
		{"nothing right after a table", "select * from users |", ""},
		{"nothing right after a column", "select id | from users", ""},
		{"nothing right after a star", "select * | from users", ""},
		{"nothing right after a value", "select * from users where id = 1 |", ""},
		{"nothing right after a text", "select * from users where name = 'x' |", ""},
		{"nothing right after a bracket", "select sum(id) | from users", ""},
		{"nothing right after null", "select * from users where id is null |", ""},
		{"a keyword right after a value", "select * from users where id = 1 o|", "order"},
		{"columns after an operator", "select * from user_stats where user_id = |", "user_id visits user_stats"},
		{"columns after times", "select 2 * | from user_stats", "user_id visits user_stats"},
		{"columns after and", "select * from user_stats where 1 and |", "user_id visits user_stats"},
		{"no name for an alias", "select id as n| from users", ""},

		{"in a text", "select 'us|", ""},
		{"in a closed text", "select 'us|' from users", ""},
		{"in a comment", "select 1 -- us|", ""},
		{"in a number", "select 1|", ""},
		{"already complete", "select * from users where name|", ""},
		{"already complete, with others", "select * from order|", "orders `order`"},
		{"another statement", "select * from users; select n|", "name null"},
		{"the next statement does not count", "select to|; select * from users", "total"},
		{"nothing at all", "|", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cursor := strings.Index(tt.text, "|")
			got := At(strings.Replace(tt.text, "|", "", 1), cursor, syntax, schema)
			var inserts []string
			for _, item := range got.Items {
				inserts = append(inserts, item.Insert)
			}
			if joined := strings.Join(inserts, " "); joined != tt.want {
				t.Errorf("%s\ngot  %s\nwant %s", tt.text, joined, tt.want)
			}
		})
	}
}

func TestItems(t *testing.T) {
	at := func(text string) Completions {
		cursor := strings.Index(text, "|")
		return At(strings.Replace(text, "|", "", 1), cursor, syntax, schema)
	}
	for _, tt := range []struct {
		text string
		want Completions
	}{
		{"select u.na| from users u", Completions{2, []Item{{Column, "name", "name", "name", "int · users"}}}},
		{"select `od| from `order`", Completions{3, []Item{{Column, "odd name", "`odd name", "`odd name`", "int · order"}}}},
		{"select to| from orders", Completions{2, []Item{{Column, "total", "total", "total", "int · orders"}}}},
		{"select * from user_s|", Completions{6, []Item{{View, "user_stats", "user_stats", "user_stats", ""}}}},
		{"use l|", Completions{1, []Item{{Namespace, "logs", "logs", "logs", ""}}}},
		{"select id| from users u, orders", Completions{2, []Item{
			{Column, "u.id", "id", "u.id", "int · users"}, {Column, "orders.id", "id", "orders.id", "int · orders"},
			{Column, "user_id", "user_id", "user_id", "int · orders"}}}},
	} {
		if got := at(tt.text); got.Replace != tt.want.Replace || !slices.Equal(got.Items, tt.want.Items) {
			t.Errorf("%s\ngot  %+v\nwant %+v", tt.text, got, tt.want)
		}
	}
}

// Names come from the database, and may contain anything.
func TestNamesAreCleaned(t *testing.T) {
	nasty := db.Schema{Tables: []db.Table{{Name: "t", Columns: []db.Column{
		{Name: "a\x1b[31m\nb", Type: "enum('" + strings.Repeat("é", 500) + "')"},
	}}}}
	got := At("select a from t", 8, syntax, nasty).Items
	if len(got) == 0 || strings.ContainsAny(got[0].Label+got[0].Detail, "\x1b\n") || len([]rune(got[0].Detail)) > 50 || !strings.HasSuffix(got[0].Detail, " · t") {
		t.Errorf("shown as %+q", got)
	}
	if len(got) > 0 && got[0].Insert != "`a\x1b[31m\nb`" {
		t.Errorf("inserts %q, which is another name", got[0].Insert)
	}
}

// A file grows over the years, and each key asks for suggestions at some place in it.
// Splitting the text into tokens takes twice as long for twice the text, so that is what
// we compare with: on the same text, a slow or busy machine slows down both.
func TestLongFilesAreCheap(t *testing.T) {
	const statement = "select a.id, b.name from orders a join customers b on a.id = b.id where a.total > 10 and b.name like 'x%' order by a.id;\n"
	cost := func(work func()) time.Duration {
		took := time.Hour
		for range 5 {
			begin := time.Now()
			work()
			took = min(took, time.Since(begin))
		}
		return took
	}
	// Without a semicolon it is all one statement, as in a long insert.
	for name, text := range map[string]string{"statements": statement, "one statement": strings.ReplaceAll(statement, ";", ""), "values": "(1, 'a', null), "} {
		text = strings.Repeat(text, 160_000/len(text)) + "select "
		splitting := cost(func() { sqltext.Tokens(text, syntax) })
		suggesting := cost(func() { At(text, len(text), syntax, shop) })
		if suggesting > 100*splitting { // 16 at most when this was written, and over 400 when it grew with the square
			t.Errorf("%s: suggesting takes %d times as long as splitting, %v", name, suggesting/splitting, suggesting)
		}
	}
}

// Every key press may ask, so this has to be quick even for a huge schema.
func TestHugeSchemas(t *testing.T) {
	huge := db.Schema{Current: "s"}
	for i := range 5000 {
		table := db.Table{Namespace: "s", Name: fmt.Sprintf("table_%d", i)}
		for j := range 20 {
			table.Columns = append(table.Columns, db.Column{Name: fmt.Sprintf("column_%d_%d", i, j), Type: "int"})
		}
		huge.Tables = append(huge.Tables, table)
	}
	filling := syntax
	filling.Snippets = []sqltext.Snippet{{After: []string{"insert into <table>"}, Text: "<table> (<columns>) values (<values>)"}}
	for _, text := range []string{"select c", "select * from t", "select c from table_1, table_4999", "insert into t", "select umn_4999", "select * from ble_4999"} {
		cursor := len("select c")
		if !strings.HasPrefix(text, "select c") {
			// Snippets cost more than names.
			cursor = len(text)
		}
		var got Completions
		took := time.Hour
		for range 5 { // the best of them, as other programs may interrupt one
			begin := time.Now()
			got = At(text, cursor, filling, huge)
			took = min(took, time.Since(begin))
		}
		if took > 50*time.Millisecond {
			t.Errorf("%q took %v", text, took)
		}
		if len(got.Items) == 0 || len(got.Items) > MaxItems {
			t.Errorf("%q: %d items", text, len(got.Items))
		}
		if !slices.ContainsFunc(got.Items, func(it Item) bool { return it.Kind != Snippet }) {
			t.Errorf("%q: snippets leave no room for names", text)
		}
	}
}

func FuzzAt(f *testing.F) {
	f.Add("with a (b) as (select `x`.y from (a.b c, d)) insert into q (", 20)
	f.Fuzz(func(t *testing.T, text string, cursor int) {
		got := At(text, cursor, syntax, schema)
		if got.Replace < 0 || got.Replace > min(max(cursor, 0), len(text)) {
			t.Errorf("At(%q, %d) replaces %d bytes", text, cursor, got.Replace)
		}
	})
}
