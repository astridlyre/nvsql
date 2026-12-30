package dbtest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/complete"
	"flat9.dev/nvsql/internal/db"
)

// completes checks that the database takes every name that completion puts in for the
// column it stands for, and that the usual names get no quotes.
func (s Subject) completes(t *testing.T) {
	session := s.session(t)
	lister, ok := session.db.(db.Lister)
	if !ok {
		t.Skip("lists nothing")
	}
	syntax := s.Adapter.Describe().Syntax
	columns := []string{
		"plain", "Order", "select", "left", "user", "a b", "it's", "tick`s", `say "hi"`, "é", "x$y", "1st", "ÀB", "end", "all", "camelCase",
		"name", "total", "customer_id", "_x",
	}
	usual := []string{"plain", "name", "total", "customer_id", "_x"}
	table := fmt.Sprintf("Mixed Case %d", time.Now().UnixNano())
	var definitions []string
	for _, column := range columns {
		definitions = append(definitions, syntax.Quoted(column)+" int")
	}
	session.must("create table "+syntax.Quoted(table)+" ("+strings.Join(definitions, ", ")+")", plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table "+syntax.Quoted(table), plenty) })
	schema, err := lister.Schema(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	suggested := func(before, after, match string) string {
		t.Helper()
		for _, item := range complete.At(before+after, len(before), syntax, schema).Items {
			if item.Match == match {
				return item.Insert
			}
		}
		t.Errorf("%q isn't suggested after %q", match, before)
		return "null"
	}
	from := suggested("select * from ", "", table)
	for _, column := range columns {
		for _, way := range []struct{ before, after, end string }{
			{"select ", " from " + from, " from " + from}, {"select x.", " from " + from + " x", " from " + from + " x"},
		} {
			insert := suggested(way.before, way.after, column)
			result, err := session.db.Run(timeout(t), way.before+insert+way.end, plenty)
			if err != nil || !slices.Equal(result.Columns, []string{column}) {
				t.Errorf("%q is put in as %s, which gives %q, %v", column, insert, result.Columns, err)
			}
			if slices.Contains(usual, column) && insert != column {
				t.Errorf("%s needs no quotes: %s", column, insert)
			}
		}
	}
}
