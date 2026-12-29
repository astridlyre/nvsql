package sqlite

import (
	"context"
	"fmt"
	"strings"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/db"
)

// everything is a limit that only a broken file reaches.
var everything = db.Limit{Rows: 100_000, Bytes: 64 << 20}

// aside opens the file once more, because a connection can do only one thing at
// a time.
func (s *session) aside(ctx context.Context) (*session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn, err := driver.OpenConn(s.path, driver.OpenReadOnly)
	if err != nil {
		return nil, err
	}
	return &session{conn: conn}, nil
}

func literal(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

// Definition implements db.Inspector.
func (s *session) Definition(ctx context.Context, object db.Object) (string, error) {
	other, err := s.aside(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = other.Close() }()
	found, err := other.Run(ctx, "select sql from sqlite_schema where type = "+literal(string(object.Kind))+" and name = "+literal(object.Name), everything)
	if err != nil {
		return "", err
	}
	if len(found.Rows) == 0 {
		return "", fmt.Errorf("%s is not there any more", object.Name)
	}
	return found.Rows[0][0].Text, nil
}
