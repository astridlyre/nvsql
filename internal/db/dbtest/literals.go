package dbtest

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// writesValues checks that a value we read can be used to find its row again.
func (s Subject) writesValues(t *testing.T) {
	session, syntax := s.session(t), s.Adapter.Describe().Syntax
	if syntax.Bytes == "" {
		t.Skip("doesn't say how to write a value")
	}
	name := fmt.Sprintf("literals_%d", time.Now().UnixNano())
	session.must("create table "+name+" "+strings.NewReplacer(s.Types...).Replace("(id int, t varchar(300), b varbinary(300), n decimal(30, 5), d datetime)"), plenty)
	t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table "+name, plenty) })
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	id := 0
	for column, values := range map[string][]db.Value{
		"t": texts("it's", `a\`, `\' or 1 = 1 -- `, `'; drop table x; --`, "a\nb\r\n\t", "é😀", "", `"q" `+"`x`", "%_", "null", "/*! x */ ? :a @b $1"),
		"b": {{Kind: db.Binary, Text: string(all)}, {Kind: db.Binary}, {Kind: db.Binary, Text: "'"}},
		"n": {{Kind: db.Number, Text: "-12.5"}, {Kind: db.Number, Text: "1234567890123"}, {Kind: db.Number, Text: "0"}},
		"d": texts("2024-02-29 23:59:58"),
	} {
		for _, value := range values {
			id++
			literal, ok := db.Literal(value, syntax)
			if !ok {
				t.Errorf("no way to write %+q", value)
				continue
			}
			session.must(fmt.Sprintf("insert into %s (id, %s) values (%d, %s)", name, column, id, literal), plenty)
			statement := fmt.Sprintf("select id, %s from %s where %s = %s", column, name, column, literal)
			if sqltext.Changes(statement, syntax) {
				t.Errorf("%q looks like a change", statement)
			}
			got := session.must(statement, plenty)
			if len(got.Rows) != 1 || got.Rows[0][0].Text != fmt.Sprint(id) || column != "n" && got.Rows[0][1] != value {
				t.Errorf("%+q finds %+q", value, got.Rows)
			}
		}
	}
	for _, value := range []db.Value{{}, {Kind: db.Number, Text: "1 or 1"}, {Kind: db.Number, Text: "NaN"}, {Kind: db.Number}} {
		if literal, ok := db.Literal(value, syntax); ok {
			t.Errorf("%+v is written as %q", value, literal)
		}
	}
}

func texts(list ...string) []db.Value {
	values := make([]db.Value, len(list))
	for i, text := range list {
		values[i] = db.Value{Kind: db.Text, Text: text}
	}
	return values
}
