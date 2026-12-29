package mysql

import (
	"context"
	"database/sql"

	"flat9.dev/nvsql/internal/db"
)

// maxColumns keeps a server with very many databases from taking forever. The
// current database comes first.
const maxColumns = 200_000

const maxObjects = 50_000

const listColumns = `
	select t.table_schema, t.table_name, t.table_type like '%VIEW', c.column_name, c.column_type
	from information_schema.tables t
	join information_schema.columns c on c.table_schema = t.table_schema and c.table_name = t.table_name
	order by t.table_schema <> ?, t.table_schema, t.table_name, c.ordinal_position
	limit ?`

const listObjects = `
	select routine_schema as namespace, 'procedure' as kind, routine_name as name
	from information_schema.routines where routine_type = 'PROCEDURE'
	union all
	select event_schema, 'event', event_name from information_schema.events
	order by namespace, kind, name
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
	if schema.Tables, err = tables(ctx, conn, schema.Current); err != nil {
		return db.Schema{}, err
	}
	schema.Objects, err = objects(ctx, conn)
	return schema, err
}

func tables(ctx context.Context, conn *sql.Conn, current string) ([]db.Table, error) {
	rows, err := conn.QueryContext(ctx, listColumns, current, maxColumns)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []db.Table
	for rows.Next() {
		var table db.Table
		var column db.Column
		if err := rows.Scan(&table.Namespace, &table.Name, &table.View, &column.Name, &column.Type); err != nil {
			return nil, err
		}
		last := len(list) - 1
		if last < 0 || list[last].Name != table.Name || list[last].Namespace != table.Namespace {
			list = append(list, table)
			last++
		}
		list[last].Columns = append(list[last].Columns, column)
	}
	return list, rows.Err()
}

func objects(ctx context.Context, conn *sql.Conn) ([]db.Object, error) {
	rows, err := conn.QueryContext(ctx, listObjects, maxObjects)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []db.Object
	for rows.Next() {
		var object db.Object
		if err := rows.Scan(&object.Namespace, &object.Kind, &object.Name); err != nil {
			return nil, err
		}
		list = append(list, object)
	}
	return list, rows.Err()
}
