package sqltext

import (
	"math/rand/v2"
	"strings"
	"testing"
)

var plain = Syntax{
	Quotes:       []Quote{{Open: '\'', Close: '\'', Backslash: true}, {Open: '`', Close: '`', Names: true}},
	LineComments: []LineComment{{Start: "--"}},
	Keywords:     []string{"SELECT", "DISTINCT", "AND", "BY", "FROM", "ON", "WHERE", "INTO", "JOIN", "SET", "UPDATE", "KEY", "TABLE", "AS", "ORDER", "GROUP", "HAVING"},
}

// The place to find is between « and ».
func TestLocate(t *testing.T) {
	at := func(text string) func(string) Mistake {
		return func(statement string) Mistake { return Mistake{Found: true, At: strings.Index(statement, text)} }
	}
	name := func(name string, clause Clause) func(string) Mistake {
		return func(string) Mistake { return Mistake{Name: name, Clause: clause} }
	}
	end := func(statement string) Mistake { return Mistake{Found: true, At: len(statement)} }
	for _, tt := range []struct {
		statement string
		mistake   func(string) Mistake
	}{
		{"select 1 «from1» x", at("from1")},
		{"select z.«»nme", func(string) Mistake { return Mistake{Found: true, At: 9} }}, // replaced below
		{"select «z.`n m`.x» from t", at("z.")},
		{"select «'a b'» 1", at("'a")},
		{"select «'a»\nb' 1", at("'a")},
		{"select 1 «+»", end},
		{"select 1 «+»\n -- more\n", end},
		{"«»-- nothing", end},
		{"select «)»", at(")")},

		{"select «nme» from t", name("nme", Fields)},
		{"select «NME» from t", name("nme", Fields)},
		{"select «`n``e`» from t", name("n`e", Fields)},
		{"select 'nme', «nme» from t -- nme", name("nme", Fields)},
		{"select id as nme from t where «nme» = 1", name("nme", Filter)},
		{"select id nme from t where «nme» = 1", name("nme", Filter)},
		{"select id as nme, «nme» from t", name("nme", Fields)},
		{"select id nme, «nme» from t", name("nme", Fields)},
		{"select (id) nme, «nme» from t", name("nme", Fields)},
		{"select distinct «nme», nme from t", name("nme", Fields)},
		{"select a from t where «nme» > 1 and nme < 5", name("nme", Filter)},
		{"select a from t where f(«nme») order by nme", name("nme", Filter)},
		{"select a from t join u on «t.nme» = u.nme where t.nme", name("t.nme", Joining)},
		{"select nme from t group by «nme»", name("nme", Grouping)},
		{"select nme from t having «nme» order by nme", name("nme", Having)},
		{"select nme from t order by «nme»", name("nme", Ordering)},
		{"insert into t (id, «nme») values (1, 2)", name("nme", Fields)},
		{"insert into nme (id, «nme») select id, 1 from nme", name("nme", Fields)},
		{"update t set «nme» = 1 where nme", name("nme", Fields)},
		{"insert into t values (1) on duplicate key update «nme» = 1", name("nme", Fields)},
		{"insert into nme values (1) on duplicate key update «nme» = 1", name("nme", Fields)},
		{"select a from t where «nme»", name("nme", "window")}, // a clause we don't know
		{"select a from t where «nme»", name("nme", Ordering)}, // the only one there is

		{"select nope from «nope»", name("shop.nope", Tables)},
		{"select nope.a from t join «nope» on nope.a", name("shop.nope", Tables)},
		{"select * from «shop.nope»", name("shop.nope", Tables)},
		{"select * from «`shop`.nope» where x", name("shop.nope", Tables)},
		{"select * from «nope» where a in (select b from nope)", name("shop.nope", Tables)},
		{"update «nope» set nope = 1", name("nope", Tables)},
		{"delete from «nope»", name("nope", Tables)},
		{"select «nofn»(1)", name("shop.nofn", "")},
		{"select * from «nodb».t", func(string) Mistake { return Mistake{Name: "nodb", Owner: true} }},
		{"select * from «`nodb`».t", func(string) Mistake { return Mistake{Name: "nodb", Owner: true} }},

		// Not sure, so only the first word.
		{"-- a\n «»select a, (select nme from u) from t where nme", name("nme", "window")},
		{"«»select nme, (select nme from u) from t", name("nme", Fields)},
		{"«»select 1", name("nme", Fields)},
		{"«»insert into t select nme from u on duplicate key update nme = 1", name("nme", Fields)},
		{"«»select othernme from t", name("nme", Fields)},
		{"«»select 'nme'", name("nme", Fields)},
		{"«»select nme.id from t", name("nme", Fields)},
		{"«»select id as nme from v", name("nme", "")}, // inside of a view
		{"«»insert into t values (1)", func(string) Mistake { return Mistake{Message: "Duplicate entry"} }},
	} {
		if tt.statement == "select z.«»nme" {
			tt.statement = "select «z.nme»" // from the middle of a name
		}
		statement := strings.NewReplacer("«", "", "»", "").Replace(tt.statement)
		start, end := Locate(statement, tt.mistake(statement), plain)
		if start < 0 || end < start || end > len(statement) {
			t.Errorf("%s: %d to %d", tt.statement, start, end)
			continue
		}
		if got := statement[:start] + "«" + statement[start:end] + "»" + statement[end:]; got != tt.statement {
			t.Errorf("got  %s\nwant %s", got, tt.statement)
		}
	}
}

// Whatever a database says about whatever text, the place is in the statement.
func TestLocateStaysInside(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9)) //nolint:gosec // only makes up text
	pieces := []string{"select ", "from ", "nme", "`nme", "`", "'", ".", "\n", "é", "(", ")", ")", "--", "/*", "as ", ",", " ", "where ", "\xff", "into ", ";"}
	for range 20000 {
		var text strings.Builder
		for range random.IntN(12) {
			text.WriteString(pieces[random.IntN(len(pieces))])
		}
		statement := text.String()
		mistake := Mistake{
			Found: random.IntN(2) == 0, At: random.IntN(40) - 5, Name: []string{"", "nme", ".", "é"}[random.IntN(4)],
			Clause: []Clause{"", Fields, Tables, Filter}[random.IntN(4)], Owner: random.IntN(2) == 0,
		}
		start, end := Locate(statement, mistake, plain)
		if start < 0 || end < start || end > len(statement) || strings.Contains(statement[start:end], "\n") {
			t.Fatalf("%d to %d for %+v in %q", start, end, mistake, statement)
		}
	}
}

func TestFindTellsWhere(t *testing.T) {
	text := "-- one\nselect 1;\n\n  select 2 ;"
	for cursor := range len(text) + 1 {
		statement, start := Find(text, cursor, plain)
		if text[start:start+len(statement)] != statement || statement != At(text, cursor, plain) {
			t.Fatalf("at %d: %q from %d", cursor, statement, start)
		}
	}
	if _, start := Find(text, len(text)-1, plain); start != strings.Index(text, "select 2") {
		t.Errorf("starts at %d", start)
	}
}
