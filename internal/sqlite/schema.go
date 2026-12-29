package sqlite

import (
	"context"
	"fmt"
	"strings"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/db"
)

var (
	keywords = strings.Fields(`
		select from where and or not in is null like glob between exists as distinct
		join left inner cross full outer on using group by having order asc desc limit offset nulls first last
		union all except intersect with recursive case when then else end over partition window filter
		insert into values update set delete replace ignore conflict do nothing returning
		create alter drop table view index trigger virtual temp temporary rename column add
		primary key foreign references unique constraint default autoincrement check strict without rowid
		integer text real blob numeric
		begin commit rollback transaction savepoint release pragma explain query plan analyze vacuum attach detach reindex
		if collate nocase`)

	functions = strings.Fields(`
		count sum total avg min max group_concat string_agg
		coalesce ifnull nullif iif cast typeof
		substr lower upper trim ltrim rtrim length replace instr printf format hex unhex quote char unicode
		round abs sign random floor ceil sqrt power mod
		date time datetime julianday strftime unixepoch timediff
		json json_extract json_object json_array json_group_array json_group_object json_each json_tree json_type json_valid
		row_number rank dense_rank lag lead first_value last_value ntile
		changes last_insert_rowid sqlite_version`)

	// Others see a change only once its transaction ends.
	reshaping = []string{"create", "alter", "drop", "commit", "end"}
)

// namespace is what SQLite calls the file that was opened.
const namespace = "main"

// Schema implements db.Lister. It opens the file once more, because a
// connection can do only one thing at a time.
func (s *session) Schema(ctx context.Context) (db.Schema, error) {
	if err := ctx.Err(); err != nil {
		return db.Schema{}, err
	}
	conn, err := driver.OpenConn(s.path, driver.OpenReadOnly)
	if err != nil {
		return db.Schema{}, err
	}
	other := &session{conn: conn}
	defer func() { _ = other.Close() }()

	all := db.Limit{Rows: 100_000, Bytes: 64 << 20}
	tables, err := other.Run(ctx, "select name, type = 'view' from sqlite_schema where type in ('table', 'view') and name not like 'sqlite\\_%' escape '\\' order by name", all)
	if err != nil {
		return db.Schema{}, err
	}
	schema := db.Schema{Current: namespace}
	for _, row := range tables.Rows {
		table := db.Table{Namespace: namespace, Name: row[0].Text, View: row[1].Text == "1"}
		text := "'" + strings.ReplaceAll(table.Name, "'", "''") + "'"
		columns, err := other.Run(ctx, fmt.Sprintf("select name, lower(type) from pragma_table_info(%s)", text), all)
		if ctx.Err() != nil {
			return db.Schema{}, ctx.Err()
		}
		// A view over something that is gone gives an error. Its name is still
		// worth knowing.
		if err == nil {
			for _, column := range columns.Rows {
				table.Columns = append(table.Columns, db.Column{Name: column[0].Text, Type: column[1].Text})
			}
		}
		schema.Tables = append(schema.Tables, table)
	}
	return schema, nil
}
