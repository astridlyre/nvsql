package sqlite

import "flat9.dev/nvsql/internal/sqltext"

var snippets = []sqltext.Snippet{
	{After: []string{"insert into <table>", "insert or replace into <table>", "insert or ignore into <table>", "replace into <table>"}, Text: "<table> (<columns>)\nvalues (<values>);"},
	{After: []string{"update <table>"}, Text: "<table> set <column> = <value>\nwhere <condition>;"},
	{After: []string{"delete from <table>"}, Text: "<table>\nwhere <condition>;"},
	{
		After: []string{"create table <new>", "create table if not exists <new>", "create temporary table <new>"},
		Text:  "<new> (\n  id integer primary key,\n  <column> <type>\n);",
	},
}
