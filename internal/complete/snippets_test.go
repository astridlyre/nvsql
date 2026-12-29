package complete

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

func TestSnippets(t *testing.T) {
	filling := syntax
	filling.Snippets = []sqltext.Snippet{
		{After: []string{"insert into <table>", "insert ignore into <table>"}, Text: "<table> (<columns>)\nvalues (<values>);"},
		{After: []string{"update <table>"}, Text: "<table> set <column> = <value>\nwhere <condition>;"},
		{After: []string{"create table <new>"}, Text: "<new> (\n  id int,\n  <column> <type>\n);"},
	}
	known := db.Schema{Current: "shop", Tables: []db.Table{
		{Namespace: "shop", Name: "users", Columns: []db.Column{{Name: "id", Filled: true}, {Name: "name"}, {Name: "e-mail"}}},
		{Namespace: "shop", Name: "odd }$1\\ one", Columns: []db.Column{{Name: "a}$2\\"}}},
		{Namespace: "shop", Name: "ids", Columns: []db.Column{{Name: "id", Filled: true}}},
		{Namespace: "shop", Name: "unknown"},
		{Namespace: "shop", Name: "user_view", View: true, Columns: columns("id")},
		{Namespace: "logs", Name: "events", Columns: columns("at")},
	}}
	const users = "users (name, `e-mail`)\nvalues (${1:<name>}, ${2:<e-mail>});$0"
	tests := []struct{ name, text, label, want string }{
		{"insert", "insert into us|", "users (name, `e-mail`) …", users},
		{"insert, the name is complete", "insert into users|", "users (name, `e-mail`) …", users},
		{"insert ignore", "insert ignore into us|", "users (name, `e-mail`) …", users},
		{"insert in capitals", "INSERT INTO us|", "users (name, `e-mail`) …", "users (name, `e-mail`)\nVALUES (${1:<name>}, ${2:<e-mail>});$0"},
		{"insert into another database", "insert into logs.e|", "events (at) …", "events (at)\nvalues (${1:<at>});$0"},
		{"odd names", "insert into od|", "`odd }$1\\ one` (`a}$2\\`) …", "`odd \\}\\$1\\\\ one` (`a\\}\\$2\\\\`)\nvalues (${1:<a\\}\\$2\\\\>});$0"},
		{"update", "update us|", "users set <column> = <value> …", "users set ${1:<column>} = ${2:<value>}\nwhere ${3:<condition>};$0"},
		{"create", "create table fresh|", "fresh ( …", "fresh (\n  id int,\n  ${1:<column>} ${2:<type>}\n);$0"},
		{"create, without a name yet", "create table |", "<name> ( …", "${1:<name>} (\n  id int,\n  ${2:<column>} ${3:<type>}\n);$0"},
		{"the semicolon is there", "insert into us|;", "users (name, `e-mail`) …", strings.Replace(users, ";$0", "$0", 1)},
		{"another statement follows", "insert into us|;\nselect 1", "users (name, `e-mail`) …", strings.Replace(users, ";$0", "$0", 1)},

		{"a query below", "insert into us|\n\nselect * from orders", "users (name, `e-mail`) …", users},
		{"a query right below", "insert into us|\nselect 1", "users (name, `e-mail`) …", users},
		{"an unfinished query above", "select 1\n\ninsert into us|", "users (name, `e-mail`) …", users},
		{"after a space", "insert into users |", "(name, `e-mail`) …", strings.TrimPrefix(users, "users ")},
		{"after a space, elsewhere", "insert into logs.events |", "(at) …", "(at)\nvalues (${1:<at>});$0"},
		{"after a space, update", "update users |", "set <column> = <value> …", "set ${1:<column>} = ${2:<value>}\nwhere ${3:<condition>};$0"},
		{"after a space, create", "create table fresh |", "( …", "(\n  id int,\n  ${1:<column>} ${2:<type>}\n);$0"},
		{"after a space, all of it", "insert into users | above\n;", "", ""},
		{"after a space, half a name", "insert into us |", "", ""},
		{"on the next line", "insert into users\n|", "", ""},

		{"the rest is there", "insert into us| (name) values (1)", "", ""},
		{"nothing to give", "insert into id|", "", ""},
		{"columns not known", "insert into unk|", "", ""},
		{"a view", "insert into user_v|", "", ""},
		{"a query", "select * from us|", "", ""},
		{"in quotes", "insert into `us|", "", ""},
		{"later in the statement", "insert into users select * from us|", "", ""},
	}
	for _, tt := range tests {
		cursor := strings.Index(tt.text, "|")
		var found []Item
		for _, item := range At(strings.Replace(tt.text, "|", "", 1), cursor, filling, known).Items {
			if item.Kind == Snippet {
				found = append(found, item)
			}
		}
		if tt.want == "" {
			if len(found) > 0 {
				t.Errorf("%s: %s\ngot %+v", tt.name, tt.text, found)
			}
			continue
		}
		if len(found) != 1 || found[0].Insert != tt.want || found[0].Label != tt.label {
			t.Errorf("%s: %s\ngot  %+q\nwant %q, %q", tt.name, tt.text, found, tt.label, tt.want)
		}
	}
	// Neovim shows the match in the text while a snippet is selected.
	for text, want := range map[string]string{"insert into us": "users", "insert into users ": "(name,", "update users ": "set"} {
		items := At(text, len(text), filling, known).Items
		if last := items[len(items)-1]; last.Kind != Snippet || last.Match != want {
			t.Errorf("%q: %+v, want the match %q", text, last, want)
		}
	}
	// The plain names come first: ctrl+y must go on doing what it did.
	if items := At("insert into us", 14, filling, known).Items; len(items) < 3 || items[0].Kind != Table || items[len(items)-1].Kind != Snippet {
		t.Errorf("order: %+v", items)
	}
}
