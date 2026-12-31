package sqlite

import (
	"slices"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// Somebody else may have made a file, and its views and triggers run when we only look.
// SQLite keeps dangerous functions out of them, such as load_extension. Of the others it
// could refuse those that it doesn't call harmless (`pragma trusted_schema = off`), but
// that would break honest views, and there is nothing dangerous among them. An update
// could change that.
func TestSchemasCanDoNoHarm(t *testing.T) {
	s := fresh(t, "")
	names := func(query string) (names []string) {
		t.Helper()
		result, err := s.Run(t.Context(), query, db.Limit{Rows: 1000, Bytes: 1 << 20})
		if err != nil || len(result.Rows) == 0 {
			t.Fatalf("%s: %d rows, %v", query, len(result.Rows), err)
		}
		for _, row := range result.Rows {
			names = append(names, row[0].Text)
		}
		return names
	}
	const harmless, onlyDirectly = "0x200000", "0x80000"
	search := []string{"fts5", "fts5_get_locale", "match", "snippet", "highlight", "bm25", "rtreecheck", "rtreenode", "rtreedepth"}
	for _, name := range names("select distinct name from pragma_function_list where flags & " + harmless + " = 0 and flags & " + onlyDirectly + " = 0") {
		if !slices.Contains(search, name) {
			t.Errorf("a view could call %s: is it harmless?", name)
		}
	}
	tables := []string{"dbstat", "sqlite_dbpage", "geopoly", "fts5", "fts5vocab", "rtree", "rtree_i32"} // the first two only directly
	for _, name := range names("select name from pragma_module_list where name not like 'pragma%'") {
		if !slices.Contains(tables, name) {
			t.Errorf("a view could read %s: is it harmless?", name)
		}
	}
	for _, query := range []string{"select load_extension('x')", "select * from dbstat", "select * from sqlite_dbpage"} {
		if _, err := s.Run(t.Context(), "create view v as "+query, everything); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Run(t.Context(), "select * from v", everything); err == nil {
			t.Errorf("a view may: %s", query)
		}
		if _, err := s.Run(t.Context(), "drop view v", everything); err != nil {
			t.Fatal(err)
		}
	}
}
