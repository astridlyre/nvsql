package sqlite

import (
	"context"
	"fmt"
	"strings"

	"flat9.dev/nvsql/internal/db"
)

var (
	keywords = strings.Fields(`
		select from where and or not in is null like glob between exists as distinct
		join left inner cross full outer on using group by having order asc desc limit offset nulls first last
		union all except intersect with recursive case when then else end over partition window filter
		insert into values update set delete replace ignore conflict do nothing returning
		create alter drop table view index trigger virtual temp temporary rename column add
		primary key foreign references unique constraint default autoincrement check strict without rowid
		integer text real blob numeric
		begin commit rollback transaction savepoint release pragma explain query plan analyze vacuum attach detach reindex
		if collate nocase`)

	functions = strings.Fields(`
		count sum total avg min max group_concat string_agg
		coalesce ifnull nullif iif cast typeof
		substr lower upper trim ltrim rtrim length replace instr printf format hex unhex quote char unicode
		round abs sign random floor ceil sqrt power mod
		date time datetime julianday strftime unixepoch timediff
		json json_extract json_object json_array json_group_array json_group_object json_each json_tree json_type json_valid
		row_number rank dense_rank lag lead first_value last_value ntile
		changes last_insert_rowid sqlite_version`)

	// familiar are all the others but those that read files or load code.
	familiar = strings.Fields(`
		acos acosh asin asinh atan atan2 atanh bm25 ceiling concat concat_ws cos cosh cume_dist current_date
		current_time current_timestamp degrees exp fts5 fts5_get_locale fts5_insttoken fts5_locale fts5_source_id
		geopoly_area geopoly_bbox geopoly_blob geopoly_ccw geopoly_contains_point geopoly_debug geopoly_group_bbox
		geopoly_json geopoly_overlap geopoly_regular geopoly_svg geopoly_within geopoly_xform highlight
		json_array_length jsonb jsonb_array jsonb_extract jsonb_group_array jsonb_group_object jsonb_insert
		jsonb_object jsonb_patch jsonb_remove jsonb_replace jsonb_set json_error_position json_insert json_patch
		json_pretty json_quote json_remove json_replace json_set likelihood likely ln log log10 log2 match nth_value
		octet_length percent_rank pi pow radians randomblob rtreecheck rtreedepth rtreenode sin sinh snippet soundex
		sqlite_compileoption_get sqlite_compileoption_used sqlite_log sqlite_offset sqlite_source_id substring
		subtype tan tanh total_changes trunc unlikely zeroblob
		unistr unistr_quote json_array_insert jsonb_array_insert`)

	// Others see a change only once its transaction ends.
	reshaping = []string{"create", "alter", "drop", "commit", "end"}
	// PRAGMA is missing, as some of them change the file.
	reading = map[string][]string{
		"select": nil, "values": nil, "with": {"insert", "update", "delete", "replace"}, "explain": nil,
		"begin": nil, "commit": nil, "end": nil, "rollback": nil, "savepoint": nil, "release": nil,
	}
)

// namespace is what SQLite calls the file that was opened.
const namespace = "main"

// listColumns also says which ones SQLite fills in: the generated ones, and an
// integer that is the whole primary key, as that is the number of the row.
const listColumns = `
	select name, lower(type), hidden in (2, 3) or
	  pk = 1 and lower(type) = 'integer'
	  and (select count(*) from pragma_table_xinfo(TABLE) where pk > 0) = 1
	  and not exists (select 1 from pragma_table_list(TABLE) where wr)
	from pragma_table_xinfo(TABLE) where hidden <> 1`

// Schema implements db.Lister.
func (s *session) Schema(ctx context.Context) (db.Schema, error) {
	other, err := s.aside(ctx)
	if err != nil {
		return db.Schema{}, err
	}
	defer func() { _ = other.Close() }()

	tables, err := other.Run(ctx, "select name, type = 'view' from sqlite_schema where type in ('table', 'view') and name not like 'sqlite\\_%' escape '\\' order by name", everything)
	if err != nil {
		return db.Schema{}, err
	}
	schema := db.Schema{Current: namespace}
	for _, row := range tables.Rows {
		table := db.Table{Namespace: namespace, Name: row[0].Text, View: row[1].Text == "1"}
		columns, err := other.Run(ctx, strings.ReplaceAll(listColumns, "TABLE", literal(table.Name)), everything)
		if ctx.Err() != nil {
			return db.Schema{}, ctx.Err()
		}
		// A view over something that is gone gives an error. Its name is still
		// worth knowing.
		if err == nil {
			for _, column := range columns.Rows {
				table.Columns = append(table.Columns, db.Column{Name: column[0].Text, Type: column[1].Text, Filled: column[2].Text == "1"})
			}
		}
		schema.Tables = append(schema.Tables, table)
	}
	// The tables are worth knowing without them, too.
	references, err := other.Run(ctx, fmt.Sprintf(listReferences, ""), everything)
	if ctx.Err() != nil {
		return db.Schema{}, ctx.Err()
	}
	if err == nil {
		addReferences(schema.Tables, references.Rows)
	}
	return schema, nil
}

func addReferences(tables []db.Table, rows [][]db.Value) {
	at := make(map[string]int, len(tables))
	for i, table := range tables {
		at[table.Name] = i
	}
	for _, values := range rows {
		row := texts(values)
		if i, ok := at[row[0]]; ok {
			other := db.Object{Namespace: namespace, Kind: db.BaseTable, Name: row[2]}
			tables[i].RefersTo = addReference(tables[i].RefersTo, row, other)
		}
	}
	for _, table := range tables {
		unnumber(table.RefersTo)
	}
}
