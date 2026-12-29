package sqlite

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

const (
	// The statement tells the conditions and expressions that have no name.
	listIndexes = `
	select l.name, coalesce(x.name, '(expression)') || iif(x."desc", ' desc', ''), l."unique", l.origin,
	  iif(l.partial or exists (select 1 from pragma_index_xinfo(l.name) where key and name is null),
	    (select sql from sqlite_schema where type = 'index' and name = l.name), '')
	from pragma_index_list(%s) l, pragma_index_xinfo(l.name) x
	where x.key
	order by l.origin <> 'pk', l.name, x.seqno`

	// A foreign key may leave out the columns it refers to, which then are the
	// primary key, and write the name of the table in other letters.
	listReferences = `
	select m.name, f.id, coalesce(t.name, f."table"), f."from",
	  coalesce(f."to", (select name from pragma_table_info(f."table") where pk = f.seq + 1), ''), lower(f.on_delete), lower(f.on_update)
	from sqlite_schema m, pragma_foreign_key_list(m.name) f
	left join sqlite_schema t on t.type = 'table' and t.name = f."table" collate nocase
	where m.type = 'table'%s
	order by m.name, f.id desc, f.seq`
	refersTo   = ` and m.name = %s collate nocase`
	referredBy = ` and f."table" = %s collate nocase`

	listTriggers = `select name, sql from sqlite_schema where type = 'trigger' and tbl_name = %s collate nocase order by name`
)

// origins says where an index is from, unless it was created by itself.
var origins = map[string]string{"pk": "primary key", "u": "unique constraint"}

// About implements db.Inspector.
func (s *session) About(ctx context.Context, table db.Object) (db.About, error) {
	other, err := s.aside(ctx)
	if err != nil {
		return db.About{}, err
	}
	defer func() { _ = other.Close() }()
	var about db.About
	name := literal(table.Name)
	for _, list := range []struct {
		query string
		add   func(row []string)
	}{
		{fmt.Sprintf(listIndexes, name), func(row []string) { about.Indexes = addIndex(about.Indexes, row) }},
		{fmt.Sprintf(listReferences, fmt.Sprintf(refersTo, name)), func(row []string) {
			about.RefersTo = addReference(about.RefersTo, row, db.Object{Namespace: table.Namespace, Kind: db.BaseTable, Name: row[2]})
		}},
		{fmt.Sprintf(listReferences, fmt.Sprintf(referredBy, name)), func(row []string) {
			about.ReferredBy = addReference(about.ReferredBy, row, db.Object{Namespace: table.Namespace, Kind: db.BaseTable, Name: row[0]})
		}},
		{fmt.Sprintf(listTriggers, name), func(row []string) {
			trigger := db.Object{Namespace: table.Namespace, Kind: db.Trigger, Name: row[0]}
			about.Triggers = append(about.Triggers, db.TableTrigger{Object: trigger, When: whenRuns(row[1])})
		}},
	} {
		found, err := other.Run(ctx, list.query, everything)
		if err != nil {
			return db.About{}, err
		}
		for _, row := range found.Rows {
			list.add(texts(row))
		}
	}
	unnumber(about.RefersTo)
	unnumber(about.ReferredBy)
	return about, nil
}

func texts(row []db.Value) []string {
	list := make([]string, len(row))
	for i, value := range row {
		list[i] = value.Text
	}
	return list
}

// unnumber takes away the numbers that stood in for names, once all columns are
// in place.
func unnumber(references []db.Reference) {
	for i := range references {
		references[i].Name = ""
	}
}

func addIndex(indexes []db.Index, row []string) []db.Index {
	name, column, unique, origin, statement := row[0], row[1], row[2] == "1", origins[row[3]], row[4]
	if last := len(indexes) - 1; last >= 0 && indexes[last].Name == name {
		indexes[last].Columns = append(indexes[last].Columns, column)
		return indexes
	}
	var details []string
	if unique {
		details = append(details, "unique")
	}
	for _, detail := range []string{origin, statement} {
		if detail != "" {
			details = append(details, detail)
		}
	}
	return append(indexes, db.Index{Name: name, Columns: []string{column}, Details: details})
}

// addReference adds a column to the last reference, or starts another one. They
// have no names, only numbers for each table, and those come one lower each time.
func addReference(references []db.Reference, row []string, other db.Object) []db.Reference {
	id, from, to := row[1], row[3], row[4]
	if last := len(references) - 1; last >= 0 && references[last].Name == id && references[last].Other == other {
		references[last].From, references[last].To = append(references[last].From, from), append(references[last].To, to)
		return references
	}
	reference := db.Reference{Name: id, Other: other, From: []string{from}, To: []string{to}}
	for i, when := range []string{"on delete ", "on update "} {
		if does := row[5+i]; does != "no action" {
			reference.Details = append(reference.Details, when+does)
		}
	}
	return append(references, reference)
}

// whenRuns reads it from the statement that creates a trigger, which is the only
// place that tells: the words before "on", such as "before insert".
func whenRuns(statement string) string {
	starts := []string{"before", "after", "instead", "insert", "update", "delete"}
	var words []string
	for _, token := range sqltext.Tokens(statement, syntax) {
		word := strings.ToLower(statement[token.Start:token.End])
		switch {
		case token.Kind == sqltext.Blank || token.Kind == sqltext.Comment:
		case token.Kind == sqltext.Word && word == "on":
			return strings.ReplaceAll(strings.Join(words, " "), " ,", ",")
		case len(words) > 0:
			words = append(words, statement[token.Start:token.End])
		case token.Kind == sqltext.Word && slices.Contains(starts, word):
			words = append(words, word)
		}
	}
	return ""
}
