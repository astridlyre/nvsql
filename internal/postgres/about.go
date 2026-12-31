package postgres

import (
	"context"
	"strconv"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

var _ db.Inspector = (*session)(nil)

const (
	refersTo   = listReferences + ` and n.nspname = $1 and c.relname = $2` + inKeyOrder
	referredBy = listReferences + ` and m.nspname = $1 and d.relname = $2` + inKeyOrder

	// One row for each column of an index, first those it is ordered by.
	listIndexes = `
	select i.relname, pg_get_indexdef(i.oid, k.place::int, true), x.indoption[k.place - 1]::int, k.place > x.indnkeyatts,
	  x.indisunique, m.amname, coalesce(pg_get_expr(x.indpred, x.indrelid, true), ''), x.indisvalid
	from pg_index x
	join pg_class i on i.oid = x.indexrelid join pg_am m on m.oid = i.relam
	join pg_class c on c.oid = x.indrelid join pg_namespace n on n.oid = c.relnamespace
	cross join generate_series(1, x.indnatts) k (place)
	where n.nspname = $1 and c.relname = $2
	order by not x.indisprimary, i.relname, k.place`

	listTriggers = `
	select g.tgname, g.tgtype::int, g.tgenabled
	from pg_trigger g join pg_class c on c.oid = g.tgrelid join pg_namespace n on n.oid = c.relnamespace
	where n.nspname = $1 and c.relname = $2 and not g.tgisinternal
	order by g.tgname` // which is also how they run
)

// About implements db.Inspector.
func (s *session) About(ctx context.Context, table db.Object) (db.About, error) {
	of := []string{table.Namespace, table.Name}
	found, err := s.names.ask(ctx,
		query{listIndexes, 8, of}, query{refersTo, keyColumns, of}, query{referredBy, keyColumns, of}, query{listTriggers, 3, of},
	)
	if err != nil {
		return db.About{}, err
	}
	about := db.About{Indexes: readIndexes(found[0])}
	for _, row := range found[1] {
		key := readKey(row)
		about.RefersTo = key.addTo(about.RefersTo, key.there)
	}
	for _, row := range found[2] {
		key := readKey(row)
		about.ReferredBy = key.addTo(about.ReferredBy, key.here)
	}
	for _, row := range found[3] {
		about.Triggers = append(about.Triggers, db.TableTrigger{
			Object: db.Object{Namespace: table.Namespace, Kind: db.Trigger, Name: row[0], Of: table.Name},
			When:   whenRuns(row[1], row[2]),
		})
	}
	return about, nil
}

// directions are what an index says about the order of a column.
var directions = map[string]string{"0": "", "1": " desc nulls last", "2": " nulls first", "3": " desc"}

func readIndexes(rows [][]string) []db.Index {
	var indexes []db.Index
	var with [][]string // of each index, the columns it only carries
	var where []string
	var invalid []bool
	for _, row := range rows {
		last := len(indexes) - 1
		if last < 0 || indexes[last].Name != row[0] {
			var details []string
			if row[4] == "t" {
				details = append(details, "unique")
			}
			indexes = append(indexes, db.Index{Name: row[0], Details: append(details, row[5])})
			with, where, invalid = append(with, nil), append(where, row[6]), append(invalid, row[7] != "t")
			last++
		}
		if row[3] == "t" {
			with[last] = append(with[last], row[1])
			continue
		}
		indexes[last].Columns = append(indexes[last].Columns, row[1]+directions[row[2]])
	}
	for i := range indexes {
		if with[i] != nil {
			indexes[i].Details = append(indexes[i].Details, "with "+strings.Join(with[i], ", "))
		}
		if where[i] != "" {
			indexes[i].Details = append(indexes[i].Details, "where "+where[i])
		}
		if invalid[i] {
			indexes[i].Details = append(indexes[i].Details, "invalid")
		}
	}
	return indexes
}

// occasions are the bits of a trigger's type.
var occasions = []struct {
	bit  int
	name string
}{{4, "insert"}, {16, "update"}, {8, "delete"}, {32, "truncate"}}

func whenRuns(kind, enabled string) string {
	bits, _ := strconv.Atoi(kind) // a smallint of the catalog
	when := "after "
	switch {
	case bits&2 != 0:
		when = "before "
	case bits&64 != 0:
		when = "instead of "
	}
	var events []string
	for _, occasion := range occasions {
		if bits&occasion.bit != 0 {
			events = append(events, occasion.name)
		}
	}
	when += strings.Join(events, " or ")
	if enabled == "D" {
		when += ", disabled"
	}
	return when
}
