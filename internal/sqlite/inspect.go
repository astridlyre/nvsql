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

// listIndexes shows the statement as well, for the conditions and expressions
// that have no name.
const listIndexes = `
	select l.name,
	  (select group_concat(coalesce(x.name, '(expression)') || iif(x."desc", ' desc', ''), ', ' order by x.seqno)
	   from pragma_index_xinfo(l.name) x where x.key) as columns,
	  iif(l."unique", 'yes', 'no') as "unique",
	  case l.origin when 'c' then 'create index' when 'u' then 'unique constraint' else 'primary key' end as origin,
	  (select sql from sqlite_schema where type = 'index' and name = l.name) as statement
	from pragma_index_list(%s) l
	order by l.origin <> 'pk', l.name`

// Indexes implements db.Inspector.
func (s *session) Indexes(ctx context.Context, table db.Object) (db.Result, error) {
	other, err := s.aside(ctx)
	if err != nil {
		return db.Result{}, err
	}
	defer func() { _ = other.Close() }()
	return other.Run(ctx, fmt.Sprintf(listIndexes, literal(table.Name)), everything)
}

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
