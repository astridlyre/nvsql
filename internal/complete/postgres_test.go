package complete

import (
	"math/rand/v2"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// small is like PostgreSQL: names without quotes are in small letters.
var small = sqltext.Syntax{
	Quotes:       []sqltext.Quote{{Open: '\'', Close: '\''}, {Prefix: "e", Open: '\'', Close: '\'', Backslash: true}, {Open: '"', Close: '"', Names: true}},
	LineComments: []sqltext.LineComment{{Start: "--"}}, DollarQuotes: true, NestedComments: true,
	Keywords:  []string{"select", "from", "where", "on", "conflict", "do", "update", "set", "type", "insert", "into", "returning", "nothing", "using", "merge", "when", "matched", "then", "date"},
	Functions: []string{"count"}, Types: []string{"date", "int", "interval"},
	Reserved: []string{"select", "from", "where", "on", "order"}, SmallNames: true, Overloading: true, Implicit: []string{"pg_catalog"}, Namespace: "schema",
	Phrases: []string{"drop function <function>", "call <procedure>", "refresh materialized view <matview>", "... conflict do nothing", "... conflict do update set", "... do update set", "... then update set"},
}

var shop = db.Schema{Current: "shop", Tables: []db.Table{
	{Namespace: "shop", Name: "Order", Columns: columns("Id", "type"), RefersTo: []db.Reference{{Other: db.Object{Namespace: "shop", Kind: db.BaseTable, Name: "users"}, From: []string{"Id"}, To: []string{"uid"}}}},
	{Namespace: "shop", Name: "order", Columns: columns("small", "mail")},
	{Namespace: "shop", Name: "users", Columns: columns("uid", "mail")},
	{Namespace: "shop", Name: "kept", View: true, Stored: true, Columns: columns("total")},
	{Namespace: "shop", Name: "lines", Columns: columns("nr"), RefersTo: []db.Reference{{Other: db.Object{Namespace: "shop", Kind: db.BaseTable, Name: "Order"}, From: []string{"nr"}, To: []string{"Id"}}}},
	{Namespace: "Odd", Name: "things", Columns: columns("n")},
	{Namespace: "pg_catalog", Name: "pg_class", Columns: columns("relname", "relkind")},
	{Namespace: "pg_catalog", Name: "pg_attribute", Columns: columns("attname")},
}, Objects: []db.Object{
	{Namespace: "shop", Kind: db.Function, Name: "add(integer, integer)"}, {Namespace: "shop", Kind: db.Function, Name: "add(text)"},
	{Namespace: "shop", Kind: db.Function, Name: "Mixed()"}, {Namespace: "Odd", Kind: db.Function, Name: "adder()"},
	{Namespace: "shop", Kind: db.Procedure, Name: "tidy(integer)"},
}}

func TestSmallNames(t *testing.T) {
	for _, tt := range []struct{ name, text, want string }{
		{"capitals and reserved words need quotes", "select * from o|", `"Order" "order" "Odd"`},
		{"others don't", "select t| from \"Order\"", "type then"},
		{"columns of the one in quotes", `select | from "Order"`, `"Id" type "Order"`},
		{"columns of the one without", `select | from "order"`, `small mail "order"`},
		{"and of another in capitals", "select u.| from USERS U", "uid mail"},
		{"an alias in capitals is a small one", "select mai| from users U join \"order\" o", "u.mail o.mail"},
		{"a wrong case still helps", "select | from kepT", "total kept"},
		{"a schema with capitals", `select * from "Odd".|`, "things"},
		{"a name with its quote open", `select * from "Or|`, `"Order" "order"`},
		{"a join of the right one", `select * from users u join "Order" o on |`, `o."Id" = u.uid uid mail "Id" type u o`},
		{"no join of the wrong one", `select * from users u join "order" o on |`, "uid u.mail small o.mail u o"},

		{"a key to the one in capitals", `select * from lines l join "Order" o on o|`, `o."Id" = l.nr on`},
		{"which the other is not", `select * from lines l join "order" o on o|`, "on"},
		{"no tables to change a type by", "alter table users alter column uid type int using ma|", "mail matched"},
		{"tables of the system", "select * from pg_c|", "pg_class pg_catalog"},
		{"but not at once", "select * from |", `"Order" "order" users kept lines "Odd" pg_catalog`},
		{"columns of these", "select relk| from pg_class", "relkind"},

		{"own functions", "select ad| from users", "add"},
		{"with capitals", "select mix| from users", `"Mixed"`},
		{"of another schema", `select "Odd".|`, "things"},
		{"to drop, with arguments", "drop function a|", "add(integer, integer) add(text)"},
		{"to call, without", "call t|", "tidy"},
		{"a materialized view", "refresh materialized view |", `kept "Odd" pg_catalog`},

		{"types", "select mail::i| from users", "int interval"},
		{"no types after one colon", "select x[1:ui|] from users", "uid"},

		{"after a conflict", "insert into users (mail) values ('x') on conflict |", "do"},
		{"what to update", "insert into users (mail) values ('x') on conflict (uid) do update set m|", `mail "Mixed" merge matched`},
		{"the word after it", "insert into users (mail) values ('x') on conflict (uid) do update |", "set"},
		{"also with a condition", `merge into users u using "order" o on true when matched and uid > 1 then update |`, "set"},
		{"a column called conflict", "select exc| from users where conflict = 1", ""},
		{"no tables to join by", "select * from users join \"order\" using |", `uid users.mail small "order".mail users "order"`},
		{"in the end of a function", "do $$ select 1 from users $|$", ""},
		{"in the tag of a function", "do $bo|dy$ select 1 from users $body$", ""},
		{"what was refused", "insert into users (mail) values ('x') on conflict (uid) do update set mail = excluded.|", "uid mail"},
		{"its name", "insert into users (mail) values ('x') on conflict (uid) do update set mail = exc|", "excluded"},
		{"not without a conflict", "select exc| from users", ""},
		{"what to return", "insert into users (mail) values ('x') returning u|", "uid users update using"},
		{"tables to merge", "merge into users u using o|", `"Order" "order" "Odd"`},
		{"columns to merge", `merge into users u using "order" o on o.small = u.uid when matched then update set ui|`, "uid"},
		{"tables to delete by", "delete from users using o|", `"Order" "order" "Odd"`},
		{"columns to join by", "select * from users join \"order\" using (ui|", "uid"},

		{"in a function", "create function f() returns int language sql as $$ select sm| from \"order\"; select 1 $$;", "small"},
		{"in one that isn't finished", "create function f() returns int as $body$ begin delete from us|", "users"},
		{"the second statement of it", "do $$ begin select 1; select ma| from users; end $$", "mail matched"},
		{"not in a text", "select $$ select ma| from users $$", ""},
		{"not after it", "select $$x$$ |", ""},
	} {
		cursor := strings.Index(tt.text, "|")
		var inserts []string
		for _, item := range At(strings.Replace(tt.text, "|", "", 1), cursor, small, shop).Items {
			inserts = append(inserts, item.Insert)
		}
		if got := strings.Join(inserts, " "); got != tt.want {
			t.Errorf("%s: %s\ngot  %s\nwant %s", tt.name, tt.text, got, tt.want)
		}
	}
}

func TestSmallNamesDescribed(t *testing.T) {
	for text, want := range map[string]string{
		`select * from "Or|der"`: "Order · table · 2 columns", "select * from OR|DER": "order · table", "select * from ke|pt": "kept · materialized view",
		"select * from pg_cl|ass":                                                            "pg_catalog.pg_class · table",
		"create function f() as $$ select ui|d from users u $$":                              "users.uid  int",
		"insert into users values (1) on conflict (uid) do update set mail = excluded.ma|il": "users.mail  int",
	} {
		got := Describe(strings.Replace(text, "|", "", 1), strings.Index(text, "|"), small, shop)
		if !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// The cursor can be anywhere, in text of any kind.
func TestAnywhereInDollars(t *testing.T) {
	pieces := []string{"do ", "create ", "$", "$$", "$a$", " select ", "users", "\"", "'", ";", "/*", "*/", "::", "excluded.", "on conflict ", "é", "\n", "("}
	random := rand.New(rand.NewPCG(5, 4)) //nolint:gosec // only makes text
	for range 3000 {
		var text strings.Builder
		for range random.IntN(12) {
			text.WriteString(pieces[random.IntN(len(pieces))])
		}
		for cursor := range text.Len() + 1 {
			if found := At(text.String(), cursor, small, shop); found.Replace > cursor {
				t.Fatalf("%q at %d replaces %d bytes", text.String(), cursor, found.Replace)
			}
			Describe(text.String(), cursor, small, shop)
		}
	}
}
