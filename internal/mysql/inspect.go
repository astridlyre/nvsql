package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

// Definition implements db.Inspector.
func (s *session) Definition(ctx context.Context, object db.Object) (definition string, err error) {
	err = s.aside(ctx, func(conn *sql.Conn) (err error) { definition, err = define(ctx, conn, object); return err })
	return definition, err
}

func define(ctx context.Context, conn *sql.Conn, object db.Object) (string, error) {
	rows, err := conn.QueryContext(ctx, "show create "+string(object.Kind)+" "+quote(object.Namespace)+"."+quote(object.Name))
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil {
		return "", err
	}
	statement := slices.IndexFunc(names, isDefinition)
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
