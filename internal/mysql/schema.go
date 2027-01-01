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
	select t.table_schema, t.table_name, t.table_type like '%VIEW', c.column_name, c.column_type,
	  c.extra like '%auto_increment%' or c.extra like '% GENERATED%'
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
	return s.schema(ctx, maxColumns, maxObjects)
}

func (s *session) schema(ctx context.Context, columnLimit, objectLimit int) (schema db.Schema, err error) {
	err = s.aside(ctx, func(conn *sql.Conn) (err error) {
		schema, err = s.readSchema(ctx, conn, columnLimit, objectLimit)
		return err
	})
	return schema, err
}

func (s *session) readSchema(ctx context.Context, conn *sql.Conn, columnLimit, objectLimit int) (db.Schema, error) {
	// The session may have moved to another database. Asking it would have to
	// wait for its query, and would wipe its warnings.
	var schema db.Schema
	err := conn.QueryRowContext(ctx, "select coalesce(max(db), '') from information_schema.processlist where id = ?", s.id).Scan(&schema.Current)
	if err != nil {
		return db.Schema{}, err
	}
	schema.Others = "Other databases"
	if schema.Current == "" {
		schema.Others = "Databases"
	}
	var fewerTables, fewerObjects bool
	if schema.Tables, fewerTables, err = tables(ctx, conn, schema.Current, columnLimit); err != nil {
		return db.Schema{}, err
	}
	if err = addReferences(ctx, conn, schema.Tables); err != nil {
		return db.Schema{}, err
	}
	schema.Objects, fewerObjects, err = objects(ctx, conn, objectLimit)
	schema.Partial = fewerTables || fewerObjects
	return schema, err
}

// tables lists tables with at most limit columns in all, and says whether there
// are more. It asks for one column too many to find out.
func tables(ctx context.Context, conn *sql.Conn, current string, limit int) ([]db.Table, bool, error) {
	rows, err := conn.QueryContext(ctx, listColumns, current, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	var list []db.Table
	for read := 0; rows.Next(); read++ {
		var table db.Table
		var column db.Column
		if err := rows.Scan(&table.Namespace, &table.Name, &table.View, &column.Name, &column.Type, &column.Filled); err != nil {
			return nil, false, err
		}
		last := len(list) - 1
		if last < 0 || list[last].Name != table.Name || list[last].Namespace != table.Namespace {
			if read == limit {
				return list, true, nil
			}
			list = append(list, table)
			last++
		}
		if read == limit { // half a table would look like a whole one
			return list[:last], true, nil
		}
		list[last].Columns = append(list[last].Columns, column)
	}
	return list, false, rows.Err()
}

// objects is like tables, for everything else.
func objects(ctx context.Context, conn *sql.Conn, limit int) ([]db.Object, bool, error) {
	rows, err := conn.QueryContext(ctx, listObjects, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	var list []db.Object
	for rows.Next() {
		var object db.Object
		if err := rows.Scan(&object.Namespace, &object.Kind, &object.Name); err != nil {
			return nil, false, err
		}
		if len(list) == limit {
			return list, true, nil
		}
		list = append(list, object)
	}
	return list, false, rows.Err()
}

// addReferences gives the tables their foreign keys. A key of a table that isn't
// in the list is left out.
func addReferences(ctx context.Context, conn *sql.Conn, tables []db.Table) error {
	at := make(map[db.Object]int, len(tables))
	for i, table := range tables {
		at[table.Object()] = i
	}
	rows, err := conn.QueryContext(ctx, allReferences)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		row, err := scanReference(rows)
		if err != nil {
			return err
		}
		if i, ok := at[row.here]; ok {
			tables[i].RefersTo = row.addTo(tables[i].RefersTo, row.there)
		}
	}
	return rows.Err()
}
