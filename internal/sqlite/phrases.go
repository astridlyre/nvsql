package sqlite

// phrases are those that people type, not all of the grammar.
var phrases = []string{
	"create table <new>", "create table if not exists <new>", "create table <new> as select", "create temporary table <new>",
	"create temporary table if not exists <new>", "create virtual table <new> using",
	"create index <new> on <table>", "create index if not exists <new> on <table>", "create unique index <new> on <table>",
	"create unique index if not exists <new> on <table>",
	"create view <new> as select", "create view if not exists <new> as select", "create temporary view <new> as select",
	"create trigger <new> after insert on <table>", "create trigger <new> after update on <table>", "create trigger <new> after delete on <table>",
	"create trigger <new> before insert on <table>", "create trigger <new> before update on <table>", "create trigger <new> before delete on <table>",
	"create trigger <new> instead of",

	"drop table <table>", "drop table if exists <table>", "drop view <view>", "drop view if exists <view>",
	"drop index", "drop index if exists", "drop trigger", "drop trigger if exists",
	"alter table <table> rename to <new>", "alter table <table> rename column", "alter table <table> add column", "alter table <table> drop column",

	"insert into <table>", "insert or replace into <table>", "insert or ignore into <table>", "replace into <table>", "delete from <table>",
	"explain query plan select", "explain query plan update <table>", "explain query plan delete from <table>", "explain select",
	"begin transaction", "begin immediate", "begin exclusive", "rollback to savepoint", "release savepoint",
	"analyze <table>", "reindex <table>", "vacuum into",

	"pragma table_info", "pragma table_xinfo", "pragma index_list", "pragma index_info", "pragma foreign_key_list", "pragma foreign_key_check",
	"pragma foreign_keys", "pragma integrity_check", "pragma quick_check", "pragma journal_mode", "pragma synchronous", "pragma cache_size",
	"pragma user_version", "pragma database_list", "pragma compile_options", "pragma optimize", "pragma wal_checkpoint",

	"... group by", "... order by", "... partition by", "... is null", "... is not null", "... is distinct from", "... union select", "... union all select",
	"... left join <table>", "... left outer join <table>", "... right join <table>", "... full join <table>",
	"... inner join <table>", "... cross join <table>", "... natural join <table>",
	"... conflict do nothing", "... conflict do update set", "... nulls first", "... nulls last",
}
