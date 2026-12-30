package dbtest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// traces checks where the columns of a result are said to be from. A wrong answer
// leads the user to a wrong row without a word, so it is worse than none.
func (s Subject) traces(t *testing.T) {
	session := s.session(t)
	tracer, ok := session.db.(db.Tracer)
	if !ok {
		t.Skip("can't trace")
	}
	session.numbers()
	schema, err := session.db.(db.Lister).Schema(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	child := fmt.Sprintf("traced_%d", time.Now().UnixNano())
	parent := child + "_p"
	for _, drop := range []string{"table " + parent, "table " + child, "view " + child + "_u", "view " + child + "_v"} { // the last goes first
		t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop "+drop, plenty) })
	}
	session.must("create table "+parent+" (id int primary key, owner int)", plenty)
	session.must("create table "+child+" (id int primary key, owner int, part int)", plenty)
	session.must("insert into "+parent+" values (1, 2), (2, 3), (3, 1)", plenty)
	session.must("insert into "+child+" values (1, 3, 1), (2, 1, 1), (3, 2, null)", plenty)
	session.must("create view "+child+"_v as select owner as id, id as owner from "+child, plenty)
	session.must("create view "+child+"_u as select owner as id from "+child+" union all select id from "+parent, plenty)

	traced := s.Adapter.Describe().Syntax.Traced
	trace := func(statement string, columns int) []db.Origin {
		t.Helper()
		if first := sqltext.FirstWord(statement, s.Adapter.Describe().Syntax); !slices.Contains(traced, first) {
			t.Errorf("%q isn't in Traced", first)
		}
		origins, err := tracer.Trace(timeout(t), statement, columns)
		if err != nil || len(origins) != columns {
			t.Fatalf("%s: %d origins, %v", statement, len(origins), err)
		}
		return origins
	}
	brief := func(o db.Origin) string { // such as "c.owner"
		switch {
		case o == db.Origin{}:
			return "-"
		case o.Namespace == schema.Current && o.Table == child:
			return "c." + o.Column
		case o.Namespace == schema.Current && o.Table == parent:
			return "p." + o.Column
		case o.Namespace == schema.Current && o.Table == child+"_u":
			return "u." + o.Column
		}
		return fmt.Sprintf("%+v", o)
	}
	syntax := s.Adapter.Describe().Syntax
	names := strings.NewReplacer("`a``, b`", syntax.Quoted("a`, b"), "$v", child+"_v", "$u", child+"_u", "$c", child, "$p", parent)

	// What must be known, and what must not be claimed.
	for statement, want := range map[string]string{
		"select id as owner, owner as id from $c":                                          "c.id c.owner",
		"select * from $c where id = 2":                                                    "c.id c.owner c.part", // could become a constant
		"select owner from $c where id = 99":                                               "c.owner",             // there is no such row
		"select * from $c order by owner limit 2":                                          "c.id c.owner c.part",
		"select owner from $c where 1 = 0":                                                 "c.owner",
		"select x.b, x.a from (select id as a, owner as b from $c limit 2) x":              "c.owner c.id",
		"select owner, count(*) from $c group by owner":                                    "c.owner -",
		"select distinct owner from $c;":                                                   "c.owner",
		"select owner from $c -- the end":                                                  "c.owner",
		"select id, owner from $v":                                                         "c.owner c.id",
		"select owner + 0 as owner, max(id) as id from $c group by owner":                  "- -",
		"select id from $c union select owner from $p":                                     "-",
		"(select id from $c limit 1) union all (select id from $p limit 1)":                "-",
		"select id from $u":                                                                "u.id",
		"select 'a, b' as id, ' from `x`.`y`' as owner, owner as `a``, b` from $c":         "- - c.owner",
		"select c.owner, p.owner from $c c left join $p p on p.id = c.owner":               "c.owner p.owner",
		"select (select owner from $p where id = 1) as id, id as owner from $c":            "- c.id",
		"select x.owner from (select id as owner from $p limit 3) x join $c c on c.id = 1": "p.id",
		"with x as (select id as owner from $c) select owner from x":                       "c.id",
		"select owner as a, owner as a from $c":                                            "c.owner c.owner",
	} {
		statement = names.Replace(statement)
		var got []string
		for _, o := range trace(statement, len(strings.Fields(want))) {
			got = append(got, brief(o))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s\n got %q\nwant %q", statement, strings.Join(got, " "), want)
		}
	}

	// Two rows of one table must be told apart, or a key of two columns could be
	// put together from both.
	for statement, together := range map[string]bool{
		"select a.id, a.owner from $c a join $c b on b.id = a.part":                                                         true,
		"select a.id, b.owner from $c a join $c b on b.id = a.part":                                                         false,
		"select v.id, $c.owner from $v v join $c on $c.id = v.id":                                                           false,
		"select x.id, y.owner from (select o.* from $c o limit 2) x join (select o.* from $c o limit 2) y on x.id = y.part": false,
	} {
		statement = names.Replace(statement)
		got := trace(statement, 2)
		same := got[0].Source != "" && got[0].Source == got[1].Source
		if got[0].Table != child || got[1].Table != child || same && !together || !same && together && !s.Vague {
			t.Errorf("%s: %+v", statement, got)
		}
	}

	// In the usual case there is only one row it can be. That has to be known.
	for statement, together := range map[string]bool{
		"select id, owner from $c": true, "select c.owner, p.id, c.id from $c c join $p p on p.id = c.owner": true,
		"select owner, id from $v": true, "select x.id, 1, x.owner from (select * from $c limit 2) x": true,
		"with x as (select id, owner from $c) select a.id, 1, b.owner from x a join x b on a.id = b.owner": false,
		"select a.id, 1, b.owner from $v a join $v b on a.id = b.owner":                                    false,
	} {
		statement = names.Replace(statement)
		columns := 3
		if !strings.Contains(statement, "1, ") && !strings.Contains(statement, "p.id") {
			columns = 2
		}
		got := trace(statement, columns)
		if a, b := got[0], got[columns-1]; a.Table != child || b.Table != child || (a.Source != "" && a.Source == b.Source) != together {
			t.Errorf("%s: %+v", statement, got)
		}
	}

	random := rand.New(rand.NewPCG(8, 1)) //nolint:gosec // only makes queries
	known := 0
	for range 300 {
		statement, want := s.query(random, child, parent)
		for i, o := range trace(statement, len(want)) {
			if got := brief(o); got != "-" && got != want[i] {
				t.Fatalf("%s\ncolumn %d is said to be from %s, not %s", statement, i, got, want[i])
			} else if got != "-" {
				known++
			}
		}
	}
	if known < 300 {
		t.Errorf("only %d columns are known", known)
	}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tracer.Trace(cancelled, "select 1", 1); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if _, err := tracer.Trace(timeout(t), "select * from nvsql_no_such_table", 1); err == nil || errors.Is(err, db.ErrSessionLost) {
		t.Errorf("no such table: %v", err)
	}
	if _, err := tracer.Trace(timeout(t), "select * from "+child, 2); err == nil {
		t.Error("the table has another shape by now, and nobody says so")
	}
	// A database may work out parts of it, so that can take long.
	slow, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	begin := time.Now()
	if _, err := tracer.Trace(slow, s.Slow, 1); err != nil && !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) > 5*time.Second {
		t.Errorf("a slow statement: %v after %v", err, time.Since(begin))
	}
	session.alive()
}

// query makes a statement with names that mislead, and says where its columns
// are really from.
func (s Subject) query(random *rand.Rand, child, parent string) (statement string, from []string) {
	pick := func(from ...string) string { return from[random.IntN(len(from))] }
	tables := map[string]string{"a": "c", "b": pick("c", "p"), "id": "p"} // by alias
	real := map[string]string{"c": child, "p": parent}
	columns := []string{"id", "owner"}
	var items []string
	for i := range 1 + random.IntN(4) {
		alias, column := pick("a", "b", "id"), pick(columns...)
		item, origin := alias+"."+column, tables[alias]+"."+column
		if random.IntN(5) == 0 {
			item, origin = pick("coalesce("+item+", 1)", item+" + 1", "7", "null"), "-"
		}
		items, from = append(items, fmt.Sprintf("%s as %s%d", item, pick("id", "owner", "part"), i)), append(from, origin)
	}
	statement = fmt.Sprintf("select %s%s from %s a %sjoin %s b on b.id = a.%s join %s id on id.owner = b.id%s%s",
		pick("", "", "distinct "), strings.Join(items, ", "), child, pick("", "left "), real[tables["b"]], pick(columns...), parent,
		pick("", " where a.id = 2", " where a.owner = b.owner", " where b.id = (select max(id) from "+parent+")"), pick("", " limit 3"))
	for range random.IntN(3) { // around it another, in another order
		var outer, origins []string
		for range 1 + random.IntN(3) {
			i := random.IntN(len(items))
			_, name, _ := strings.Cut(items[i], " as ")
			outer = append(outer, fmt.Sprintf("a.%s as %s%d", name, pick("id", "owner", "part"), len(outer)))
			origins = append(origins, from[i])
		}
		statement = fmt.Sprintf("select %s from (%s) a%s", strings.Join(outer, ", "), statement, pick("", " limit 5", " join "+child+" b on b.id = 1"))
		items, from = outer, origins
	}
	return statement, from
}
