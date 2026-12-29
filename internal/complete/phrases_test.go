package complete

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

func TestPhrases(t *testing.T) {
	spoken := syntax
	spoken.Keywords = append([]string{"create", "show", "drop", "table", "by", "call"}, syntax.Keywords...)
	spoken.Phrases = []string{
		"create table <new>", "create table if not exists <new>", "create table <new> like <table>", "create temporary table <new>", "create view <new> as select",
		"show events", "show errors", "show create table <table>", "show create procedure <procedure>", "show tables from <database>",
		"drop table <table>", "drop table if exists <table>", "drop view <view>", "drop event <event>", "call <procedure>", "alter table <table> add column",
		"... group by", "... order by", "... is null", "... is not null",
	}
	known := db.Schema{Current: "shop", Tables: schema.Tables, Objects: []db.Object{
		{Namespace: "shop", Kind: db.Procedure, Name: "tidy"}, {Namespace: "shop", Kind: db.Event, Name: "nightly"}, {Namespace: "logs", Kind: db.Procedure, Name: "rotate"},
	}}
	const tables = "users orders `order` user_stats logs"
	tests := []struct{ name, text, want string }{
		{"the second word", "show e|", "events errors"},
		{"words and not columns", "create t|", "table temporary"},
		{"all of them", "create |", "table temporary view"},
		{"in capitals", "SHOW E|", "EVENTS ERRORS"},
		{"across lines", "show\n  e|", "events errors"},
		{"the third word", "show create p|", "procedure"},
		{"a table", "show create table |", tables},
		{"a table by its letters", "show create table us|", "users user_stats"},
		{"a table of another database", "show create table logs.|", "events"},
		{"a table or more words", "drop table |", tables + " if"},
		{"after those words", "drop table if exists o|", "orders `order`"},
		{"a view", "drop view |", "user_stats logs"},
		{"a procedure", "call |", "tidy logs"},
		{"a procedure of another database", "call logs.|", "rotate"},
		{"an event", "drop event n|", "nightly"},
		{"a database", "show tables from |", "shop logs"},
		{"no old name for a new one", "create table us|", ""},
		{"but the words around it", "create table i|", "if"},
		{"after a new name", "create table fresh |", "like"},
		{"after a name in quotes", "create table `fresh one` l|", "like"},
		{"a table after a new name", "create table fresh like o|", "orders `order`"},
		{"after a name with a dot", "alter table logs.events a|", "add"},
		{"anywhere", "select id from users group |", "by"},
		{"anywhere, with letters", "select id from users order b|", "by"},
		{"several ways on", "select * from users where id is n|", "null not"},
		{"in the middle of one", "select * from users where id is not |", "null"},
		{"a word is not a new name", "create table if |", "not"},
		{"no words after a dot", "drop table logs.i|", ""},
		{"on is no phrase", "select * from users u join orders o on t|", "total table"},
		{"in a subquery", "select * from (select id from users group |", "by"},

		{"the start stays as it was", "s|", "show select set"},
		{"columns stay as they were", "select n| from users", "name null"},
		{"a phrase at the start only", "select create t| from orders", "total table"},
		{"a word in quotes is a name", "select * from `create` t|", "table"},
		{"finished phrases let go", "create view v as select na| from users", "name"},
		{"a bracket ends it", "create table x (t|", "table"},
	}
	for _, tt := range tests {
		cursor := strings.Index(tt.text, "|")
		var inserts []string
		for _, item := range At(strings.Replace(tt.text, "|", "", 1), cursor, spoken, known).Items {
			inserts = append(inserts, item.Insert)
		}
		if got := strings.Join(inserts, " "); got != tt.want {
			t.Errorf("%s: %s\ngot  %s\nwant %s", tt.name, tt.text, got, tt.want)
		}
	}
}
