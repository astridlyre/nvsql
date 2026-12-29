package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

const listIndexes = `
	select index_name, column_name, expression, sub_part, coalesce(collation, '') = 'D', non_unique = 0, lower(index_type), is_visible = 'YES'
	from information_schema.statistics
	where table_schema = ? and table_name = ?
	order by index_name <> 'PRIMARY', index_name, seq_in_index`

var yesNo = map[bool]string{true: "yes", false: "no"}

func text(s string) db.Value { return db.Value{Kind: db.Text, Text: s} }

// Indexes implements db.Inspector. Like Schema, it uses the pool, not the
// session's own connection.
func (s *session) Indexes(ctx context.Context, table db.Object) (db.Result, error) {
	rows, err := s.pool.QueryContext(ctx, listIndexes, table.Namespace, table.Name)
	if err != nil {
		return db.Result{}, err
	}
	defer func() { _ = rows.Close() }()

	const columns = 1 // the position of the columns in a row
	result := db.Result{Columns: []string{"name", "columns", "unique", "type", "visible"}, Affected: db.Unknown}
	for rows.Next() {
		var name, kind string
		var column, expression sql.NullString // one of them is set
		var length sql.NullInt64
		var descending, unique, visible bool
		if err := rows.Scan(&name, &column, &expression, &length, &descending, &unique, &kind, &visible); err != nil {
			return db.Result{}, err
		}
		part := column.String
		if !column.Valid {
			part = "(" + expression.String + ")"
		}
		if length.Valid {
			part += "(" + strconv.FormatInt(length.Int64, 10) + ")"
		}
		if descending {
			part += " desc"
		}
		if last := len(result.Rows) - 1; last >= 0 && result.Rows[last][0].Text == name {
			result.Rows[last][columns].Text += ", " + part
			continue
		}
		result.Rows = append(result.Rows, []db.Value{text(name), text(part), text(yesNo[unique]), text(kind), text(yesNo[visible])})
	}
	return result, rows.Err()
}

// Definition implements db.Inspector.
func (s *session) Definition(ctx context.Context, object db.Object) (string, error) {
	rows, err := s.pool.QueryContext(ctx, "show create "+string(object.Kind)+" "+quote(object.Namespace)+"."+quote(object.Name))
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil {
		return "", err
	}
	// The statement is among settings that depend on the kind.
	statement := slices.IndexFunc(names, func(name string) bool { return strings.HasPrefix(name, "Create ") })
	if statement < 0 {
		return "", fmt.Errorf("no statement among %q", names)
	}
	values := make([]sql.NullString, len(names))
	targets := make([]any, len(names))
	for i := range targets {
		targets[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return "", err
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if !values[statement].Valid {
		return "", errors.New("this user has no right to see the definition")
	}
	return values[statement].String, nil
}

func quote(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }
