package sqlite

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	driver "zombiezen.com/go/sqlite"

	"flat9.dev/nvsql/internal/sqltext"
)

func memory(t *testing.T) *driver.Conn {
	t.Helper()
	conn, err := driver.OpenConn(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// SQLite has no functions that change something, so all of them may run again.
func TestFunctionsAreFamiliar(t *testing.T) {
	stmt, _, err := memory(t).PrepareTransient("select distinct name from pragma_function_list")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Finalize() }()
	all := []string{"load_extension"} // may be missing
	for {
		row, err := stmt.Step()
		if err != nil {
			t.Fatal(err)
		}
		if !row {
			break
		}
		all = append(all, stmt.ColumnText(0))
	}
	if len(all) < 100 {
		t.Fatalf("only %d functions", len(all))
	}
	odd := []string{"load_extension", "fts3_tokenizer", "writefile", "readfile", "edit", "->", "->>"}
	for _, name := range all {
		if known := sqltext.Against(sqltext.Repeating, "select "+name+"(1)", syntax).Calls == ""; known == slices.Contains(odd, name) && !strings.HasPrefix(name, "-") {
			t.Errorf("%s: known is %v", name, known)
		}
	}
}

// SQLite's own parser says where each statement ends. Columns can be called BEGIN
// and END there.
func TestStatementsEndWhereSQLiteSays(t *testing.T) {
	conn := memory(t)
	table, _, err := conn.PrepareTransient("create table t (a, start, end, begin, trigger)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.Step(); err != nil {
		t.Fatal(err)
	}
	if err := table.Finalize(); err != nil {
		t.Fatal(err)
	}

	random := rand.New(rand.NewPCG(3, 1)) //nolint:gosec // only makes up text
	value := func() string {
		values := []string{
			"1", "'a;b'", "'it''s;'", `"a"`, "[a;]", "`a`", "a", "end", "begin", "t.end", "/* ; */ 1", "-- ;'\n 1", "x'00'", `'\'`, "(select end from t)", "a--;\n",
			"$a", "@b", ":c", "?1", "1.e2", ".5", "trigger", "'$$;$$'", "5--;x\n", "case a when 1 then ';' end", "case when begin then end else end end", "end + begin",
		}
		return values[random.IntN(len(values))]
	}
	statement := func() string {
		return []func() string{
			func() string { return "delete from t where end = " + value() + " and " + value() },
			func() string { return "update t set end = " + value() + ", begin = " + value() + " where begin > 1" },
			func() string { return "insert into t (a, end, begin) values (" + value() + ", 1, " + value() + ")" },
			func() string { return "select " + value() + ", " + value() + " from t order by end, " + value() },
			func() string { return "select " + value() + " as end from t group by begin having not end" },
		}[random.IntN(5)]()
	}
	trigger := func() string {
		body := ""
		for range 1 + random.IntN(3) {
			body += statement() + ";\n"
		}
		return "create trigger x after insert on t " + []string{"", "for each row ", "when new.end = 1 ", "when (new.begin) "}[random.IntN(4)] + "begin " + body + "end"
	}
	compared := 0
	for range 20000 {
		text := ""
		for range 1 + random.IntN(3) {
			text += []func() string{statement, statement, trigger, func() string { return "begin" }, func() string { return "end" }}[random.IntN(5)]() + ";\n"
		}
		var want []string
		rest, valid := text, true
		for strings.TrimSpace(rest) != "" && valid {
			stmt, left, err := conn.PrepareTransient(rest)
			if valid = err == nil; valid {
				_ = stmt.Finalize()
				want = append(want, sqltext.Bare(rest[:len(rest)-left], syntax))
				rest = rest[len(rest)-left:]
			}
		}
		if !valid { // such as a parameter in a trigger
			continue
		}
		compared++
		var got []string
		for _, piece := range sqltext.Pieces(text, syntax) {
			got = append(got, piece.Text)
		}
		for i := range want {
			want[i] = strings.TrimSpace(want[i])
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s\n got %q\nwant %q", text, got, want)
		}
	}
	if compared < 5000 {
		t.Errorf("only %d texts were SQL", compared)
	}
}
