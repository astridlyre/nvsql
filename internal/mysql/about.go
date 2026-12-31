package mysql

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

const (
	listIndexes = `
	select index_name, column_name, expression, sub_part, coalesce(collation, '') = 'D', non_unique = 0, lower(index_type), is_visible = 'YES'
	from information_schema.statistics
	where table_schema = ? and table_name = ?
	order by index_name <> 'PRIMARY', index_name, seq_in_index`

	// Both ends of a foreign key, one column at a time.
	listReferences = `
	select k.constraint_name, k.table_schema, k.table_name, k.referenced_table_schema, k.referenced_table_name,
	  k.column_name, k.referenced_column_name, lower(r.delete_rule), lower(r.update_rule)
	from information_schema.key_column_usage k
	join information_schema.referential_constraints r
	  on r.constraint_schema = k.constraint_schema and r.constraint_name = k.constraint_name and r.table_name = k.table_name
	where `
	allReferences = listReferences + `k.referenced_table_name is not null` + inOrder
	refersTo      = listReferences + `k.table_schema = ? and k.table_name = ? and k.referenced_table_name is not null` + inOrder
	referredBy    = listReferences + `k.referenced_table_schema = ? and k.referenced_table_name = ?` + inOrder
	inOrder       = ` order by k.table_schema, k.table_name, k.constraint_name, k.ordinal_position`

	listTriggers = `
	select trigger_schema, trigger_name, lower(concat(action_timing, ' ', event_manipulation))
	from information_schema.triggers
	where event_object_schema = ? and event_object_table = ?
	order by event_manipulation, action_timing, action_order`
)

// usual rules are the ones a foreign key has if nobody says anything. In MySQL
// they mean the same.
var usual = []string{"no action", "restrict"}

// About implements db.Inspector. Like Schema, it uses the pool, not the
// session's own connection.
func (s *session) About(ctx context.Context, table db.Object) (db.About, error) {
	var about db.About
	// Each query gets the table's namespace and name, and adds a row at a time.
	for _, list := range []struct {
		query string
		add   func(*sql.Rows) error
	}{
		{listIndexes, func(rows *sql.Rows) (err error) { about.Indexes, err = addIndex(about.Indexes, rows); return err }},
		{refersTo, func(rows *sql.Rows) (err error) {
			about.RefersTo, err = addReference(about.RefersTo, rows, true)
			return err
		}},
		{referredBy, func(rows *sql.Rows) (err error) {
			about.ReferredBy, err = addReference(about.ReferredBy, rows, false)
			return err
		}},
		{listTriggers, func(rows *sql.Rows) (err error) { about.Triggers, err = addTrigger(about.Triggers, rows); return err }},
	} {
		if err := s.each(ctx, list.query, table, list.add); err != nil {
			return db.About{}, err
		}
	}
	return about, nil
}

func (s *session) each(ctx context.Context, query string, table db.Object, add func(*sql.Rows) error) error {
	conn, release, err := s.aside(ctx)
	if err != nil {
		return err
	}
	defer release()
	rows, err := conn.QueryContext(ctx, query, table.Namespace, table.Name)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := add(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func addIndex(indexes []db.Index, rows *sql.Rows) ([]db.Index, error) {
	var name, kind string
	var column, expression sql.NullString // one of them is set
	var length sql.NullInt64
	var descending, unique, visible bool
	if err := rows.Scan(&name, &column, &expression, &length, &descending, &unique, &kind, &visible); err != nil {
		return nil, err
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
	if last := len(indexes) - 1; last >= 0 && indexes[last].Name == name {
		indexes[last].Columns = append(indexes[last].Columns, part)
		return indexes, nil
	}
	var details []string
	if unique {
		details = append(details, "unique")
	}
	details = append(details, kind)
	if !visible {
		details = append(details, "invisible")
	}
	return append(indexes, db.Index{Name: name, Columns: []string{part}, Details: details}), nil
}

// addReference adds a column to the last reference, or starts another one. there
// says that the other table is the one referred to.
func addReference(references []db.Reference, rows *sql.Rows, there bool) ([]db.Reference, error) {
	row, err := scanReference(rows)
	if err != nil {
		return nil, err
	}
	other := row.there
	if !there {
		other = row.here
	}
	return row.addTo(references, other), nil
}

// referenceRow is one column of a foreign key.
type referenceRow struct {
	name, from, to, deleting, updating string
	here, there                        db.Object
}

func scanReference(rows *sql.Rows) (referenceRow, error) {
	r := referenceRow{here: db.Object{Kind: db.BaseTable}, there: db.Object{Kind: db.BaseTable}}
	err := rows.Scan(&r.name, &r.here.Namespace, &r.here.Name, &r.there.Namespace, &r.there.Name, &r.from, &r.to, &r.deleting, &r.updating)
	return r, err
}

func (r referenceRow) addTo(references []db.Reference, other db.Object) []db.Reference {
	if last := len(references) - 1; last >= 0 && references[last].Name == r.name && references[last].Other == other {
		references[last].From, references[last].To = append(references[last].From, r.from), append(references[last].To, r.to)
		return references
	}
	reference := db.Reference{Name: r.name, Other: other, From: []string{r.from}, To: []string{r.to}}
	for _, rule := range []struct{ when, does string }{{"on delete ", r.deleting}, {"on update ", r.updating}} {
		if !slices.Contains(usual, rule.does) {
			reference.Details = append(reference.Details, rule.when+rule.does)
		}
	}
	return append(references, reference)
}

func addTrigger(triggers []db.TableTrigger, rows *sql.Rows) ([]db.TableTrigger, error) {
	trigger := db.TableTrigger{Object: db.Object{Kind: db.Trigger}}
	if err := rows.Scan(&trigger.Object.Namespace, &trigger.Object.Name, &trigger.When); err != nil {
		return nil, err
	}
	return append(triggers, trigger), nil
}

// isDefinition finds the statement in what "show create" gives. It is among
// settings that depend on the kind.
func isDefinition(column string) bool {
	return strings.HasPrefix(column, "Create ") || column == "SQL Original Statement"
}
