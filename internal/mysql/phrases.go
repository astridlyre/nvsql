package mysql

// phrases are those that people type, not all of the grammar.
var phrases = []string{
	"create table <new>", "create table if not exists <new>", "create table <new> like <table>", "create table <new> as select",
	"create temporary table <new>", "create temporary table if not exists <new>",
	"create index <new> on <table>", "create unique index <new> on <table>", "create fulltext index <new> on <table>",
	"create view <new> as select", "create or replace view <view> as select",
	"create procedure <new>", "create function <new>", "create trigger <new>", "create event <new> on schedule every", "create event <new> on schedule at",
	"create database <new>", "create database if not exists <new>", "create user", "create user if not exists", "create role",

	"drop table <table>", "drop table if exists <table>", "drop temporary table <table>", "drop temporary table if exists <table>",
	"drop view <view>", "drop view if exists <view>", "drop procedure <procedure>", "drop procedure if exists <procedure>",
	"drop event <event>", "drop event if exists <event>", "drop function", "drop function if exists", "drop trigger", "drop trigger if exists",
	"drop index", "drop database <database>", "drop database if exists <database>", "drop user", "drop user if exists",

	"alter table <table> add column", "alter table <table> add index", "alter table <table> add unique index", "alter table <table> add primary key",
	"alter table <table> add foreign key", "alter table <table> add constraint", "alter table <table> modify column", "alter table <table> change column",
	"alter table <table> alter column", "alter table <table> rename to <new>", "alter table <table> rename column", "alter table <table> rename index",
	"alter table <table> drop column", "alter table <table> drop index", "alter table <table> drop primary key", "alter table <table> drop foreign key",
	"alter table <table> engine", "alter view <view> as select", "alter event <event>", "alter database <database>", "alter user",
	"rename table <table> to <new>", "truncate table <table>", "truncate <table>",

	"show tables", "show tables from <database>", "show tables like", "show full tables", "show databases", "show databases like",
	"show table status", "show table status from <database>", "show table status like", "show columns from <table>", "show full columns from <table>",
	"show index from <table>", "show create table <table>", "show create view <view>", "show create procedure <procedure>", "show create event <event>",
	"show create function", "show create trigger", "show create database <database>", "show create user",
	"show events", "show events from <database>", "show triggers", "show triggers from <database>", "show procedure status", "show function status",
	"show processlist", "show full processlist", "show open tables", "show status", "show status like", "show global status like", "show session status like",
	"show variables", "show variables like", "show global variables like", "show session variables like",
	"show grants", "show grants for", "show warnings", "show errors", "show engines", "show engine innodb status",
	"show character set", "show collation", "show plugins", "show privileges", "show binary logs", "show replica status",

	"describe <table>", "desc <table>", "use <database>", "call <procedure>", "analyze table <table>", "optimize table <table>", "check table <table>",
	"explain select", "explain with", "explain insert into <table>", "explain update <table>", "explain delete from <table>", "explain analyze select",
	"insert into <table>", "insert ignore into <table>", "replace into <table>", "delete from <table>",
	"start transaction", "start transaction read only", "start transaction with consistent snapshot", "rollback to savepoint", "release savepoint",
	"lock tables <table>", "unlock tables", "kill query", "kill connection",
	"set global", "set session", "set names", "set session transaction isolation level", "set global transaction isolation level",

	"... group by", "... order by", "... partition by", "... is null", "... is not null", "... union select", "... union all select", "... union distinct select",
	"... left join <table>", "... left outer join <table>", "... right join <table>", "... right outer join <table>",
	"... inner join <table>", "... cross join <table>", "... natural join <table>",
	"... duplicate key update", "... for update", "... for update skip locked", "... for update nowait", "... for share",
}
