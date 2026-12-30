package postgres

import "flat9.dev/nvsql/internal/sqltext"

// phrases are those that people type, not all of the grammar. <database> is a schema here.
var phrases = []string{
	"create table <new>", "create table if not exists <new>", "create table <new> as select", "create table <new> partition of <table>",
	"create temporary table <new>", "create temporary table if not exists <new>", "create unlogged table <new>",
	"create index <new> on <table>", "create index concurrently <new> on <table>", "create index if not exists <new> on <table>",
	"create unique index <new> on <table>", "create unique index concurrently <new> on <table>",
	"create view <new> as select", "create or replace view <view> as select",
	"create materialized view <new> as select", "create materialized view if not exists <new> as select",
	"create function <new>", "create or replace function <new>", "create procedure <new>", "create or replace procedure <new>",
	"create trigger <new>", "create or replace trigger <new>", "create sequence <new>", "create sequence if not exists <new>",
	"create type <new> as enum", "create domain <new> as", "create schema <new>", "create schema if not exists <new>",
	"create extension <new>", "create extension if not exists <new>", "create role <new>", "create user <new>", "create database <new>",
	"create policy <new> on <table>", "create statistics <new>",

	"drop table <table>", "drop table if exists <table>", "drop view <view>", "drop view if exists <view>",
	"drop materialized view <matview>", "drop materialized view if exists <matview>", "drop function <function>", "drop function if exists <function>",
	"drop procedure <procedure>", "drop procedure if exists <procedure>", "drop schema <database>", "drop schema if exists <database>",
	"drop index", "drop index concurrently", "drop index if exists", "drop sequence", "drop sequence if exists", "drop type", "drop type if exists",
	"drop trigger", "drop trigger if exists", "drop policy", "drop extension", "drop role", "drop database",

	"alter table <table> add column", "alter table <table> add column if not exists", "alter table <table> add constraint",
	"alter table <table> add primary key", "alter table <table> add foreign key", "alter table <table> add unique", "alter table <table> add check",
	"alter table <table> alter column", "alter table <table> drop column", "alter table <table> drop column if exists", "alter table <table> drop constraint",
	"alter table <table> rename to <new>", "alter table <table> rename column", "alter table <table> rename constraint",
	"alter table <table> set schema <database>", "alter table <table> owner to", "alter table <table> validate constraint",
	"alter table <table> attach partition <table>", "alter table <table> detach partition <table>",
	"alter table <table> enable row level security", "alter table <table> disable row level security",
	"alter table <table> enable trigger", "alter table <table> disable trigger",
	"alter view <view> rename to <new>", "alter materialized view <matview> rename to <new>", "alter function <function>", "alter procedure <procedure>",
	"alter schema <database> rename to <new>", "alter schema <database> owner to", "alter sequence", "alter type", "alter index", "alter role", "alter default privileges",
	"truncate table <table>", "truncate <table>", "refresh materialized view <matview>", "refresh materialized view concurrently <matview>",
	"comment on table <table> is", "comment on column", "comment on view <view> is", "comment on function <function> is",

	"insert into <table>", "delete from <table>", "merge into <table> using <table>", "call <procedure>", "table <table>",
	"copy <table> from", "copy <table> to",
	"explain select", "explain with", "explain insert into <table>", "explain update <table>", "explain delete from <table>",
	"explain analyze select", "explain analyze with",
	"analyze <table>", "vacuum <table>", "vacuum analyze <table>", "vacuum full <table>", "reindex table <table>", "reindex index", "cluster <table>",
	"lock table <table> in", "grant select on <table> to", "grant all on <table> to", "revoke all on <table> from",

	"begin isolation level", "begin read only", "start transaction", "start transaction read only", "start transaction isolation level",
	"set transaction isolation level", "set transaction read only", "set constraints all deferred", "rollback to savepoint", "release savepoint",
	"set search_path to <database>", "set local search_path to <database>", "set role", "set session", "set local", "set time zone", "set statement_timeout to",
	"reset search_path", "reset all", "reset role", "discard all",
	"show search_path", "show all", "show server_version", "show time zone", "show statement_timeout", "show transaction isolation level", "show work_mem",
	"deallocate all", "listen", "notify", "unlisten",

	"... group by", "... order by", "... partition by", "... within group", "... is null", "... is not null", "... is distinct from", "... is not distinct from",
	"... nulls first", "... nulls last", "... union select", "... union all select", "... intersect select", "... except select",
	"... left join <table>", "... left outer join <table>", "... right join <table>", "... right outer join <table>",
	"... full join <table>", "... full outer join <table>", "... inner join <table>", "... cross join <table>", "... cross join lateral", "... natural join <table>",
	"... conflict do nothing", "... conflict do update set", "... do update set", "... when matched then update set", "... when matched then delete",
	"... when not matched then insert", "... when not matched then do nothing", "... then update set",
	"... for update", "... for update of", "... for update skip locked", "... for update nowait", "... for no key update", "... for share", "... at time zone",
	"... generated always as identity", "... generated by default as identity",
	"... fetch first",
}

var snippets = []sqltext.Snippet{
	{After: []string{"insert into <table>"}, Text: "<table> (<columns>)\nvalues (<values>);"},
	{After: []string{"update <table>"}, Text: "<table> set <column> = <value>\nwhere <condition>;"},
	{After: []string{"delete from <table>"}, Text: "<table>\nwhere <condition>;"},
	{
		After: []string{"create table <new>", "create table if not exists <new>", "create temporary table <new>"},
		Text:  "<new> (\n  id bigint generated always as identity primary key,\n  <column> <type>\n);",
	},
	{
		After: []string{"create function <new>", "create or replace function <new>"},
		Text:  "<new>(<arguments>) returns <type>\nlanguage sql as $$\n  <body>\n$$;",
	},
}
