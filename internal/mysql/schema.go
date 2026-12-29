package mysql

import (
	"context"

	"flat9.dev/nvsql/internal/db"
)

// maxColumns keeps a server with very many databases from taking forever. The
// current database comes first.
const maxColumns = 200_000

const listColumns = `
	select t.table_schema, t.table_name, t.table_type like '%VIEW', c.column_name, c.column_type
	from information_schema.tables t
	join information_schema.columns c on c.table_schema = t.table_schema and c.table_name = t.table_name
	order by t.table_schema <> ?, t.table_schema, t.table_name, c.ordinal_position
	limit ?`

// Schema implements db.Lister, over a connection of its own.
func (s *session) Schema(ctx context.Context) (db.Schema, error) {
	conn, err := s.pool.Conn(ctx)
	if err != nil {
		return db.Schema{}, explain(err)
	}
	defer func() { _ = conn.Close() }()

	// The session may have moved to another database. Asking it would have to
	// wait for its query, and would wipe its warnings.
	var schema db.Schema
	err = conn.QueryRowContext(ctx, "select coalesce(max(db), '') from information_schema.processlist where id = ?", s.id).Scan(&schema.Current)
	if err != nil {
		return db.Schema{}, err
	}
	schema.Others = "Other databases"
	if schema.Current == "" {
		schema.Others = "Databases"
	}
	rows, err := conn.QueryContext(ctx, listColumns, schema.Current, maxColumns)
	if err != nil {
		return db.Schema{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var table db.Table
		var column db.Column
		if err := rows.Scan(&table.Namespace, &table.Name, &table.View, &column.Name, &column.Type); err != nil {
			return db.Schema{}, err
		}
		last := len(schema.Tables) - 1
		if last < 0 || schema.Tables[last].Name != table.Name || schema.Tables[last].Namespace != table.Namespace {
			schema.Tables = append(schema.Tables, table)
			last++
		}
		schema.Tables[last].Columns = append(schema.Tables[last].Columns, column)
	}
	return schema, rows.Err()
}
