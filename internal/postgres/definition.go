package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

// Definition implements db.Inspector. PostgreSQL can write most of them by itself, but not
// that of a table.
func (s *session) Definition(ctx context.Context, object db.Object) (string, error) {
	define, ok := definitions[object.Kind]
	if !ok {
		return "", fmt.Errorf("there is no definition of a %s", object.Kind)
	}
	texts := make([]query, len(define.ask))
	for i, q := range define.ask {
		texts[i] = query{q.text, q.columns, []string{object.Namespace, object.Name}}
		if object.Of != "" {
			texts[i].with = append(texts[i].with, object.Of)
		}
	}
	found, err := s.names.ask(ctx, texts...)
	if err != nil {
		return "", err
	}
	if len(found[0]) == 0 {
		return "", fmt.Errorf("there is no %s %s.%s any more", object.Kind, object.Namespace, object.Name)
	}
	return define.write(found)
}

// definitions says for each kind what to ask, which gives nothing first if there is no such
// thing, and how to put the answers together.
var definitions = map[db.ObjectKind]struct {
	ask   []query
	write func(found [][][]string) (string, error)
}{
	db.BaseTable: {[]query{
		{text: tableFacts + ` and c.relkind in ('r', 'p', 'f')`, columns: 8}, {text: columnFacts, columns: 7}, {text: constraintFacts, columns: 3},
		{text: sequenceFacts, columns: 14}, {text: indexFacts, columns: 1}, {text: commentFacts, columns: 2}, {text: policyFacts, columns: 6},
		{text: parentFacts, columns: 1}, {text: partitionFacts, columns: 1},
	}, writeTable},
	db.View:             {[]query{{text: viewFacts + ` and c.relkind = 'v'`, columns: 5}, {text: commentFacts, columns: 2}, {text: indexFacts, columns: 1}}, writeView},
	db.MaterializedView: {[]query{{text: viewFacts + ` and c.relkind = 'm'`, columns: 5}, {text: commentFacts, columns: 2}, {text: indexFacts, columns: 1}}, writeView},
	db.Function:         {[]query{{text: routineText + ` and p.prokind in ('f', 'w')`, columns: 1}}, writeText},
	db.Procedure:        {[]query{{text: routineText + ` and p.prokind = 'p'`, columns: 1}}, writeText},
	db.Trigger:          {[]query{{text: triggerText, columns: 2}}, writeText},
}

const (
	ofRelation = ` from pg_class c join pg_namespace n on n.oid = c.relnamespace `
	named      = ` where n.nspname = $1 and c.relname = $2`

	fullName = `quote_ident(n.nspname) || '.' || quote_ident(c.relname)`

	options = `coalesce((select string_agg(quote_ident(split_part(o, '=', 1)) || ' = ' || quote_literal(substr(o, strpos(o, '=') + 1)), ', ')
	  from unnest(c.reloptions) o), '')`

	tableFacts = `
	select c.relkind, c.relpersistence = 'u', ` + options + `, coalesce(pg_get_partkeydef(c.oid), ''),
	  c.relrowsecurity, c.relforcerowsecurity, coalesce(pg_get_expr(c.relpartbound, c.oid), ''), ` + fullName + ofRelation + named

	// Those that come from a parent are left out: it brings them along.
	columnFacts = `
	select quote_ident(a.attname), format_type(a.atttypid, a.atttypmod),
	  case when a.attcollation <> y.typcollation then quote_ident(m.nspname) || '.' || quote_ident(l.collname) else '' end,
	  a.attnotnull, a.attidentity, a.attgenerated, coalesce(pg_get_expr(d.adbin, d.adrelid), '')` + ofRelation + `
	join pg_attribute a on a.attrelid = c.oid and a.attnum > 0 and not a.attisdropped and a.attislocal
	join pg_type y on y.oid = a.atttypid
	left join pg_collation l on l.oid = a.attcollation left join pg_namespace m on m.oid = l.collnamespace
	left join pg_attrdef d on d.adrelid = c.oid and d.adnum = a.attnum` + named + ` order by a.attnum`

	// PostgreSQL 18 and later list NOT NULL too. It is worth a line only if it has a name of
	// its own or says more; then the column is given.
	constraintFacts = `
	select quote_ident(x.conname), pg_get_constraintdef(x.oid), coalesce(quote_ident(a.attname), '')` + ofRelation + `
	join pg_constraint x on x.conrelid = c.oid and x.conislocal and x.contype in ('p', 'u', 'x', 'c', 'f', 'n')
	left join pg_attribute a on x.contype = 'n' and a.attrelid = c.oid and a.attnum = x.conkey[1]` + named + `
	  and (x.contype <> 'n' or x.conname <> c.relname || '_' || a.attname || '_not_null' or pg_get_constraintdef(x.oid) <> 'NOT NULL ' || quote_ident(a.attname))
	order by position(x.contype::text in 'npuxcf'), x.conname`

	// The sequences that belong to a column, whether it is an identity or has a default.
	sequenceFacts = `
	select quote_ident(a.attname), quote_ident(m.nspname) || '.' || quote_ident(q.relname),
	  q.relnamespace = c.relnamespace and q.relname = c.relname || '_' || a.attname || '_seq',
	  format_type(o.seqtypid, null), o.seqincrement,
	  o.seqmin, o.seqmin = case when o.seqincrement > 0 then 1 else b.least end,
	  o.seqmax, o.seqmax = case when o.seqincrement > 0 then b.most else -1 end,
	  o.seqstart, o.seqstart = case when o.seqincrement > 0 then o.seqmin else o.seqmax end,
	  o.seqcache, o.seqcycle, o.seqtypid = a.atttypid` + ofRelation + `
	join pg_depend e on e.refclassid = 'pg_class'::regclass and e.refobjid = c.oid and e.classid = 'pg_class'::regclass and e.deptype in ('a', 'i')
	join pg_attribute a on a.attrelid = c.oid and a.attnum = e.refobjsubid and a.attislocal
	join pg_sequence o on o.seqrelid = e.objid join pg_class q on q.oid = o.seqrelid join pg_namespace m on m.oid = q.relnamespace
	join (values ('int2'::regtype, -32768::int8, 32767::int8), ('int4', -2147483648, 2147483647), ('int8', -9223372036854775808, 9223372036854775807))
	  b (type, least, most) on b.type = o.seqtypid` + named + ` order by a.attnum`

	// An index of a partitioned table is said to be for ONLY it, which would leave it invalid.
	indexFacts = `
	select case when c.relkind = 'p' then replace(pg_get_indexdef(x.indexrelid), ' ON ONLY ', ' ON ') else pg_get_indexdef(x.indexrelid) end` + ofRelation + `
	join pg_index x on x.indrelid = c.oid join pg_class i on i.oid = x.indexrelid` + named + `
	  and not exists (select from pg_constraint k where k.conindid = x.indexrelid and k.conrelid = c.oid and k.contype in ('p', 'u', 'x'))
	order by i.relname`

	commentFacts = `
	select coalesce(quote_ident(a.attname), ''), quote_literal(d.description)` + ofRelation + `
	join pg_description d on d.classoid = 'pg_class'::regclass and d.objoid = c.oid
	left join pg_attribute a on a.attrelid = c.oid and a.attnum = d.objsubid and d.objsubid > 0` + named + ` order by d.objsubid`

	policyFacts = `
	select quote_ident(p.polname), p.polpermissive, p.polcmd,
	  (select string_agg(case r when 0 then 'public' else quote_ident(pg_get_userbyid(r)) end, ', ') from unnest(p.polroles) r),
	  coalesce(pg_get_expr(p.polqual, c.oid), ''), coalesce(pg_get_expr(p.polwithcheck, c.oid), '')` + ofRelation + `
	join pg_policy p on p.polrelid = c.oid` + named + ` order by p.polname`

	parentFacts = `
	select quote_ident(m.nspname) || '.' || quote_ident(p.relname)` + ofRelation + `
	join pg_inherits i on i.inhrelid = c.oid join pg_class p on p.oid = i.inhparent join pg_namespace m on m.oid = p.relnamespace` + named + `
	order by i.inhseqno`

	// One more than are named.
	partitionFacts = `
	select quote_ident(p.relname)` + ofRelation + `
	join pg_inherits i on i.inhparent = c.oid join pg_class p on p.oid = i.inhrelid and p.relispartition` + named + `
	order by p.relname limit 21`

	viewFacts = `
	select c.relkind = 'm', ` + options + `, pg_get_viewdef(c.oid, true), c.relispopulated, ` + fullName + ofRelation + named

	// With the function that a trigger runs, which says what it does. It has to come first,
	// or the trigger can't be made.
	triggerText = `
	select case when f.oid is not null then pg_get_functiondef(f.oid) else '' end, pg_get_triggerdef(g.oid)` + ofRelation + `
	join pg_trigger g on g.tgrelid = c.oid and not g.tgisinternal
	left join pg_proc f on f.oid = g.tgfoid and f.pronamespace <> 'pg_catalog'::regnamespace
	where n.nspname = $1 and g.tgname = $2 and c.relname = $3`
)

var routineText = `
	select pg_get_functiondef(p.oid) from pg_proc p join pg_namespace n on n.oid = p.pronamespace
	where n.nspname = $1 and ` + routineName + ` = $2`

// writeText puts one statement after the other.
func writeText(found [][][]string) (string, error) {
	var statements []string
	for _, text := range found[0][0] {
		if text = strings.TrimSpace(text); text != "" {
			statements = append(statements, text+";")
		}
	}
	return strings.Join(statements, "\n\n"), nil
}

func writeView(found [][][]string) (string, error) {
	facts := found[0][0]
	name, kind, end := facts[4], "VIEW", ""
	if facts[0] == "t" {
		kind = "MATERIALIZED VIEW"
		if facts[3] != "t" {
			end = "\nWITH NO DATA"
		}
	}
	text := "CREATE " + kind + " " + name
	if facts[1] != "" {
		text += " WITH (" + facts[1] + ")"
	}
	text += " AS\n" + strings.TrimSuffix(strings.TrimRight(facts[2], " \n"), ";") + end
	return strings.Join(slices.Concat([]string{text}, column(found[2], 0), comments(kind, name, found[1])), ";\n\n") + ";", nil
}

func column(rows [][]string, at int) []string {
	values := make([]string, len(rows))
	for i, row := range rows {
		values[i] = row[at]
	}
	return values
}

func comments(kind, name string, rows [][]string) []string {
	var statements []string
	for _, row := range rows {
		what := kind + " " + name
		if row[0] != "" {
			what = "COLUMN " + name + "." + row[0]
		}
		statements = append(statements, "COMMENT ON "+what+" IS "+row[1])
	}
	return statements
}

const tableNote = `-- PostgreSQL keeps no such statement, so nvsql wrote this from what the catalog says.
-- Left out: the owner, privileges, triggers, rules, tablespace and statistics.
`

// writeTable makes the statements for a table, in an order in which they can run.
func writeTable(found [][][]string) (string, error) {
	facts, columns, constraints, sequences := found[0][0], found[1], found[2], found[3]
	name := facts[7]
	indexes, notes, policies, parents, partitions := found[4], found[5], found[6], column(found[7], 0), column(found[8], 0)
	if facts[0] == "f" {
		return "", fmt.Errorf("nvsql can't write the definition of a foreign table yet")
	}
	owned := map[string]sequence{} // by column
	for _, row := range sequences {
		owned[row[0]] = readSequence(row)
	}
	stated := map[string]bool{} // the columns whose NOT NULL is a constraint of its own
	for _, row := range constraints {
		stated[row[2]] = true
	}

	var before, after, lines []string
	for _, row := range columns {
		c := tableColumn{name: row[0], kind: row[1], collation: row[2], filled: row[4], generated: row[5], value: row[6], required: row[3] == "t" && !stated[row[0]]}
		seq, ok := owned[c.name]
		if ok && c.filled == "" && (!c.required || !seq.serial(c.kind)) { // a default we have to make by hand
			before = append(before, "CREATE SEQUENCE "+seq.name+join(" ", append([]string{"AS " + seq.kind}, seq.options...)))
			after = append(after, "ALTER SEQUENCE "+seq.name+" OWNED BY "+name+"."+c.name)
			ok = false
		}
		lines = append(lines, c.write(seq, ok))
	}
	for _, row := range constraints {
		lines = append(lines, "CONSTRAINT "+row[0]+" "+row[1])
	}

	kind := "CREATE TABLE "
	if facts[1] == "t" {
		kind = "CREATE UNLOGGED TABLE "
	}
	text := kind + name
	switch {
	case facts[6] != "": // the rest is the same as in the whole table
		text += " PARTITION OF " + strings.Join(parents, ", ") + " " + facts[6]
	case len(lines) == 0:
		text += " ()"
	default:
		text += " (\n    " + strings.Join(lines, ",\n    ") + "\n)"
	}
	if len(parents) > 0 && facts[6] == "" {
		text += "\nINHERITS (" + strings.Join(parents, ", ") + ")"
	}
	if facts[3] != "" {
		text += "\nPARTITION BY " + facts[3]
	}
	if facts[2] != "" {
		text += "\nWITH (" + facts[2] + ")"
	}

	after = append(after, column(indexes, 0)...)
	for _, security := range []struct{ on, does string }{{facts[4], "ENABLE"}, {facts[5], "FORCE"}} {
		if security.on == "t" {
			after = append(after, "ALTER TABLE "+name+" "+security.does+" ROW LEVEL SECURITY")
		}
	}
	for _, row := range policies {
		after = append(after, policy(name, row))
	}
	after = append(after, comments("TABLE", name, notes)...)
	return tableNote + partitionNote(partitions) + "\n" + strings.Join(slices.Concat(before, []string{text}, after), ";\n\n") + ";", nil
}

// partitionNote names partitions in a comment, which a line break in a name would end.
func partitionNote(partitions []string) string {
	if len(partitions) == 0 {
		return ""
	}
	more := ""
	if len(partitions) > 20 {
		partitions, more = partitions[:20], " and more"
	}
	return "-- Its partitions: " + strings.NewReplacer("\n", " ", "\r", " ").Replace(strings.Join(partitions, ", ")) + more + "\n"
}

// join puts something before each text.
func join(before string, texts []string) string {
	var b strings.Builder
	for _, text := range texts {
		b.WriteString(before)
		b.WriteString(text)
	}
	return b.String()
}

type tableColumn struct {
	name, kind, collation    string
	filled, generated, value string // as in the catalog
	required                 bool
}

// serials are the types that stand for a whole number with a sequence.
var serials = map[string]string{"smallint": "smallserial", "integer": "serial", "bigint": "bigserial"}

// write gives the column its line. seq is its sequence, if there is one.
func (c tableColumn) write(seq sequence, has bool) string {
	if has && c.filled == "" {
		return c.name + " " + serials[c.kind]
	}
	parts := []string{c.name, c.kind}
	if c.collation != "" {
		parts = append(parts, "COLLATE "+c.collation)
	}
	switch {
	case c.generated == "s":
		parts = append(parts, "GENERATED ALWAYS AS ("+c.value+") STORED")
	case c.generated == "v":
		parts = append(parts, "GENERATED ALWAYS AS ("+c.value+") VIRTUAL")
	case c.value != "":
		parts = append(parts, "DEFAULT "+c.value)
	}
	if c.filled != "" {
		when := map[string]string{"a": "ALWAYS", "d": "BY DEFAULT"}[c.filled]
		options := seq.options
		if !seq.usual {
			options = append([]string{"SEQUENCE NAME " + seq.name}, options...)
		}
		parts = append(parts, "GENERATED "+when+" AS IDENTITY")
		if len(options) > 0 {
			parts = append(parts, "("+strings.Join(options, " ")+")")
		}
	} else if c.required {
		parts = append(parts, "NOT NULL")
	}
	return strings.Join(parts, " ")
}

// sequence is one that belongs to a column.
type sequence struct {
	name    string
	usual   bool // the name is the one PostgreSQL would choose
	kind    string
	fits    bool     // the type is that of the column
	options []string // only what is unusual
}

func readSequence(row []string) sequence {
	s := sequence{name: row[1], usual: row[2] == "t", kind: row[3], fits: row[13] == "t"}
	for _, option := range []struct {
		usual bool
		text  string
	}{
		{row[10] == "t", "START WITH " + row[9]},
		{row[4] == "1", "INCREMENT BY " + row[4]},
		{row[6] == "t", "MINVALUE " + row[5]},
		{row[8] == "t", "MAXVALUE " + row[7]},
		{row[11] == "1", "CACHE " + row[11]},
		{row[12] != "t", "CYCLE"},
	} {
		if !option.usual {
			s.options = append(s.options, option.text)
		}
	}
	return s
}

// serial says whether "serial" would make the same sequence.
func (s sequence) serial(kind string) bool {
	return s.usual && s.fits && len(s.options) == 0 && serials[kind] != ""
}

var commands = map[string]string{"r": "SELECT", "a": "INSERT", "w": "UPDATE", "d": "DELETE"}

func policy(table string, row []string) string {
	text := "CREATE POLICY " + row[0] + " ON " + table
	if row[1] != "t" {
		text += " AS RESTRICTIVE"
	}
	text += " FOR " + cmp.Or(commands[row[2]], "ALL") + " TO " + row[3]
	if row[4] != "" {
		text += " USING (" + row[4] + ")"
	}
	if row[5] != "" {
		text += " WITH CHECK (" + row[5] + ")"
	}
	return text
}
