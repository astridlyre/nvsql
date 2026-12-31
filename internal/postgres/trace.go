package postgres

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var _ db.Tracer = (*session)(nil)

// traced are the statements that can give rows of tables.
var traced = []string{"select", "with", "table", "insert", "update", "delete", "merge"}

// Trace implements db.Tracer. PostgreSQL says where columns are from when it describes a
// statement, for which it only reads it: nothing runs. It asks the session itself, as the
// tables may be temporary.
func (s *session) Trace(ctx context.Context, statement string, columns int) ([]db.Origin, error) {
	var origins []db.Origin
	err := s.Guard(ctx, func() error {
		var err error
		origins, err = s.origins(ctx, statement, map[string][]db.Origin{})
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(origins) != columns {
		return nil, fmt.Errorf("the statement gives %d columns by now, not %d", len(origins), columns)
	}
	return origins, nil
}

// A row for each column we ask about. One of a partition counts as one of the whole table.
const findColumns = `
select c.oid, a.attnum, n.nspname, t.relname, a.attname, case when c.relkind in ('v', 'm') then pg_get_viewdef(c.oid) else '' end
from pg_class c
join pg_attribute a on a.attrelid = c.oid
join pg_class t on t.oid = case when c.relispartition then pg_partition_root(c.oid)::oid else c.oid end
join pg_namespace n on n.oid = t.relnamespace
where a.attnum > 0 and (c.oid, a.attnum) in (`

// origins follows views to the tables below them. seen has the views we know already.
func (s *session) origins(ctx context.Context, statement string, seen map[string][]db.Origin) ([]db.Origin, error) {
	fields, err := s.describe(ctx, statement)
	if err != nil {
		return nil, err
	}
	place := func(f pgproto3.FieldDescription) string {
		return fmt.Sprintf("(%d,%d)", f.TableOID, f.TableAttributeNumber)
	}
	var places []string
	for _, field := range fields {
		if at := place(field); field.TableOID != 0 && !slices.Contains(places, at) {
			places = append(places, at)
		}
	}
	origins := make([]db.Origin, len(fields))
	if len(places) == 0 {
		return origins, nil
	}
	rows, err := db.Collect(db.Limit{Rows: len(places), Bytes: 1 << 26}, func(sink db.Sink) error {
		_, err := s.stream(ctx, findColumns+strings.Join(places, ",")+")", someRows, expecting(6, sink))
		return err
	})
	if err != nil {
		return nil, err
	}
	known := map[string]db.Origin{}
	single := once(statement)
	for _, row := range rows.Rows {
		table, number, view := row[0].Text, row[1].Text, row[5].Text
		origin := db.Origin{Namespace: row[2].Text, Table: row[3].Text, Column: row[4].Text, Source: table}
		if view != "" {
			below, ok := seen[table]
			if !ok {
				if below, err = s.origins(ctx, view, seen); err != nil {
					return nil, err
				}
				seen[table] = below
			}
			if at, err := strconv.Atoi(number); err == nil && at > 0 && at <= len(below) && below[at-1] != (db.Origin{}) {
				origin = below[at-1]
				if origin.Source != "" {
					origin.Source = table + " " + origin.Source
				}
			}
		}
		if !single {
			origin.Source = ""
		}
		known["("+table+","+number+")"] = origin
	}
	for i, field := range fields {
		origins[i] = known[place(field)]
	}
	return origins, nil
}

// describe asks what rows a statement would give, without running it.
func (s *session) describe(ctx context.Context, statement string) ([]pgproto3.FieldDescription, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.busy.Lock()
	defer s.busy.Unlock()
	release := s.cancelWith(ctx)
	defer release()

	server := s.conn.Frontend()
	server.SendParse(&pgproto3.Parse{Query: statement})
	server.SendDescribe(&pgproto3.Describe{ObjectType: 'S'})
	server.SendSync(&pgproto3.Sync{})
	if err := server.Flush(); err != nil {
		return nil, lost(err)
	}
	var fields []pgproto3.FieldDescription
	var problem error
	for {
		message, err := s.conn.ReceiveMessage(context.Background())
		if err != nil {
			return nil, lost(err)
		}
		switch message := message.(type) {
		case *pgproto3.RowDescription:
			fields = slices.Clone(message.Fields) // the driver uses them again
		case *pgproto3.ErrorResponse:
			problem = complaint{pgconn.ErrorResponseToPgError(message)}
		case *pgproto3.ReadyForQuery:
			if ctx.Err() != nil && problem != nil {
				problem = ctx.Err()
			}
			return fields, problem
		}
	}
}

// once says whether each table, view and WITH in a statement is there only once, so that
// all columns of one are from the same row. PostgreSQL doesn't tell two uses of a table
// apart. When in doubt, the answer is no.
func once(statement string) bool {
	seen := map[string]bool{}
	listing := []bool{false} // whether we are in a FROM, for each open bracket
	expected := false        // whether the next name is that of a table
	all := pieces(statement)
	for i := 0; i < len(all); i++ {
		word, last := all[i], len(listing)-1
		switch {
		case word == "&": // U&"…" writes a name in another way
			return false
		case expected && (word == "only" || word == "lateral"):
		case word == "(":
			listing = append(listing, expected) // still expected, if it was
		case word == ")":
			listing, expected = listing[:max(last, 1)], false
		case word == ",":
			expected = listing[last]
		case slices.Contains(begins, word):
			listing[last], expected = true, true
		case slices.Contains(ends, word):
			listing[last], expected = false, false
		case expected:
			for i+2 < len(all) && all[i+1] == "." { // only the last part counts
				i += 2
			}
			name := strings.Trim(all[i], `"`)
			if seen[name] {
				return false
			}
			seen[name], expected = true, false
		}
	}
	return true
}

// begins are the words before a table, and ends those after which a list of them is over.
var (
	begins = strings.Fields("from join using into update table")
	ends   = strings.Fields("where group having window order limit offset fetch for union intersect except returning select set values when")
)

// pieces cuts a statement into words and signs, in small letters and with the dots apart.
func pieces(statement string) []string {
	var all []string
	for _, t := range sqltext.Tokens(statement, syntax) {
		text := strings.ToLower(statement[t.Start:t.End])
		switch t.Kind { //nolint:exhaustive // the others are as they are
		case sqltext.Blank, sqltext.Comment:
			continue
		case sqltext.Word:
			for i, part := range strings.Split(text, ".") {
				if i > 0 {
					all = append(all, ".")
				}
				if part != "" {
					all = append(all, part)
				}
			}
			continue
		}
		all = append(all, text)
	}
	return all
}
