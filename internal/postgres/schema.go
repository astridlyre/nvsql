package postgres

import (
	"context"
	"strconv"

	"flat9.dev/nvsql/internal/db"
)

var _ db.Lister = (*session)(nil)

// maxColumns keeps a very big database from taking forever. The current schema comes first.
const maxColumns = 200_000

const maxObjects = 50_000

const (
	// findCurrent gets the search path of the user's session.
	setPath     = `select set_config('search_path', $1, true)` // until the end of the batch
	findCurrent = `select coalesce(current_schema(), '')`

	// visible leaves out what is temporary, which belongs to one session, and what big
	// values are kept in.
	visible = ` n.nspname !~ '^pg_(toast|temp_)' and has_schema_privilege(n.oid, 'usage') `
	// inOrder has the current schema first, and what PostgreSQL brings last.
	inOrder = ` n.nspname <> $1, n.nspname in ('pg_catalog', 'information_schema'), n.nspname `

	listReferences = `
	select x.conname, n.nspname, c.relname, m.nspname, d.relname, a.attname, b.attname,
	  x.confdeltype, x.confupdtype, x.condeferrable, x.confmatchtype
	from pg_constraint x
	join pg_class c on c.oid = x.conrelid join pg_namespace n on n.oid = c.relnamespace
	join pg_class d on d.oid = x.confrelid join pg_namespace m on m.oid = d.relnamespace
	cross join unnest(x.conkey, x.confkey) with ordinality k (here, there, place)
	join pg_attribute a on a.attrelid = c.oid and a.attnum = k.here
	join pg_attribute b on b.attrelid = d.oid and b.attnum = k.there
	where x.contype = 'f' and x.conparentid = 0` // those of partitions follow from the table's
	keyColumns = 11 // that readKey needs
	inKeyOrder = ` order by n.nspname, c.relname, x.conname, k.place`
)

var (
	listColumns = `
	select n.nspname, c.relname, c.relkind, coalesce(a.attname, ''), coalesce(` + within("format_type(a.atttypid, a.atttypmod)") + `, ''),
	  coalesce(a.attidentity <> '' or a.attgenerated <> '' or pg_get_expr(d.adbin, d.adrelid) like 'nextval(%', false)
	from pg_class c join pg_namespace n on n.oid = c.relnamespace
	left join pg_attribute a on a.attrelid = c.oid and a.attnum > 0 and not a.attisdropped
	left join pg_attrdef d on d.adrelid = c.oid and d.adnum = a.attnum
	where c.relkind in ('r', 'p', 'f', 'v', 'm') and not c.relispartition and` + visible + `
	order by` + inOrder + `, c.relname, a.attnum
	limit $2::int8`

	// Whatever an extension brought is left out, as there can be thousands.
	listRoutines = `
	select n.nspname, case p.prokind when 'p' then 'procedure' else 'function' end, ` + routineName + `
	from pg_proc p join pg_namespace n on n.oid = p.pronamespace
	where p.prokind <> 'a' and n.nspname not in ('pg_catalog', 'information_schema') and` + visible + `
	  and not exists (select from pg_depend e where e.classid = 'pg_proc'::regclass and e.objid = p.oid and e.deptype = 'e')
	order by` + inOrder + `, 2, 3
	limit $2::int8`

	// routineName has the types of the arguments, because several can share a name.
	routineName = `p.proname || '(' || coalesce((
	  select string_agg(` + within("format_type(a.type, null)") + `, ', ' order by a.place)
	  from unnest(p.proargtypes) with ordinality a (type, place)), '') || ')'`
)

// within leaves out the schema n of the type that an expression writes: it is where we are
// anyway.
func within(kind string) string {
	schema := `quote_ident(n.nspname) || '.'`
	return `case when starts_with(` + kind + `, ` + schema + `) then substr(` + kind + `, length(` + schema + `) + 1) else ` + kind + ` end`
}

// Schema implements db.Lister, over a connection of its own.
func (s *session) Schema(ctx context.Context) (db.Schema, error) {
	return s.schema(ctx, maxColumns, maxObjects)
}

func (s *session) schema(ctx context.Context, columnLimit, objectLimit int) (db.Schema, error) {
	if err := ctx.Err(); err != nil {
		return db.Schema{}, err
	}
	found, err := s.names.ask(ctx, query{setPath, 1, []string{s.searchPath()}}, query{text: findCurrent, columns: 1})
	if err != nil {
		return db.Schema{}, err
	}
	if len(found[1]) != 1 {
		return db.Schema{}, errGarbled
	}
	schema := db.Schema{Current: found[1][0][0], Others: "Other schemas"}
	if schema.Current == "" {
		schema.Others = "Schemas"
	}
	// One more than we want tells whether there are more.
	found, err = s.names.ask(ctx,
		query{listColumns, 6, []string{schema.Current, strconv.Itoa(columnLimit + 1)}},
		query{listRoutines, 3, []string{schema.Current, strconv.Itoa(objectLimit + 1)}},
		query{text: listReferences + inKeyOrder, columns: keyColumns},
	)
	if err != nil {
		return db.Schema{}, err
	}
	schema.Tables = readTables(found[0][:min(len(found[0]), columnLimit)], found[0])
	for _, row := range found[1][:min(len(found[1]), objectLimit)] {
		schema.Objects = append(schema.Objects, db.Object{Namespace: row[0], Kind: db.ObjectKind(row[1]), Name: row[2]})
	}
	schema.Partial = len(found[0]) > columnLimit || len(found[1]) > objectLimit
	addReferences(schema.Tables, found[2])
	return schema, nil
}

// searchPath is where the user's session looks for names. While that is busy, it is what it
// was before. SHOW needs no snapshot, so that "set transaction" is still possible after it.
func (s *session) searchPath() string {
	if !s.busy.TryLock() {
		s.pathLock.Lock()
		defer s.pathLock.Unlock()
		return s.path
	}
	defer s.busy.Unlock()
	path := ""
	known := false
	if !s.conn.IsClosed() && s.conn.TxStatus() != failed {
		// Not with the context of whoever asks: a cancel would spoil a transaction.
		ctx, stop := context.WithTimeout(context.Background(), cancelTimeout)
		defer stop()
		_, err := s.exchange(ctx, "show search_path", someRows, expecting(1, db.Sink{
			Columns: func([]string) error { return nil },
			Row:     func(row []db.Value) error { path, known = row[0].Text, true; return nil },
		}))
		known = known && err == nil
	}
	s.pathLock.Lock()
	defer s.pathLock.Unlock()
	if known {
		s.path = path
	}
	return s.path
}

// readTables puts the columns together. all may have one row more, which tells whether the
// last table is complete: half a table would look like a whole one.
func readTables(rows, all [][]string) []db.Table {
	var tables []db.Table
	for _, row := range rows {
		last := len(tables) - 1
		if last < 0 || tables[last].Namespace != row[0] || tables[last].Name != row[1] {
			tables = append(tables, db.Table{Namespace: row[0], Name: row[1], View: row[2] == "v" || row[2] == "m", Stored: row[2] == "m"})
			last++
		}
		if row[3] != "" {
			tables[last].Columns = append(tables[last].Columns, db.Column{Name: row[3], Type: row[4], Filled: row[5] == "t"})
		}
	}
	if last := len(tables) - 1; len(all) > len(rows) && last >= 0 {
		if next := all[len(rows)]; next[0] == tables[last].Namespace && next[1] == tables[last].Name {
			return tables[:last]
		}
	}
	return tables
}

// addReferences gives the tables, which are ours, their foreign keys.
func addReferences(tables []db.Table, rows [][]string) {
	at := make(map[db.Object]int, len(tables))
	for i, table := range tables {
		at[table.Object()] = i
	}
	for _, row := range rows {
		key := readKey(row)
		if i, ok := at[key.here]; ok {
			tables[i].RefersTo = key.addTo(tables[i].RefersTo, key.there)
		}
	}
}

// keyRow is one column of a foreign key.
type keyRow struct {
	name, from, to string
	here, there    db.Object
	details        []string
}

// rules are what a foreign key does. Doing nothing is usual.
var rules = map[string]string{"c": "cascade", "n": "set null", "d": "set default"}

func readKey(row []string) keyRow {
	key := keyRow{
		name: row[0], from: row[5], to: row[6],
		here:  db.Object{Namespace: row[1], Kind: db.BaseTable, Name: row[2]},
		there: db.Object{Namespace: row[3], Kind: db.BaseTable, Name: row[4]},
	}
	for _, detail := range []struct {
		applies bool
		text    string
	}{
		{rules[row[7]] != "", "on delete " + rules[row[7]]},
		{rules[row[8]] != "", "on update " + rules[row[8]]},
		{row[9] == "t", "deferrable"},
		{row[10] == "f", "match full"},
	} {
		if detail.applies {
			key.details = append(key.details, detail.text)
		}
	}
	return key
}

// addTo adds the column to the last reference, or starts another one. The rows of a key
// follow each other.
func (k keyRow) addTo(references []db.Reference, other db.Object) []db.Reference {
	if last := len(references) - 1; last >= 0 && references[last].Name == k.name && references[last].Other == other {
		references[last].From, references[last].To = append(references[last].From, k.from), append(references[last].To, k.to)
		return references
	}
	return append(references, db.Reference{Name: k.name, Other: other, From: []string{k.from}, To: []string{k.to}, Details: k.details})
}
