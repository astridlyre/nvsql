package sqltext

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	compound = []string{"procedure", "function", "trigger", "event"}
	mysql    = Syntax{
		Quotes:       []Quote{{Open: '\'', Close: '\'', Backslash: true}, {Open: '"', Close: '"', Backslash: true}, {Open: '`', Close: '`', Names: true}},
		LineComments: []LineComment{{Start: "--", NeedsSpace: true}, {Start: "#"}},
		LiveComment:  "/*!",
		Compound:     compound, DelimiterCommand: true,
	}
	sqlite = Syntax{
		Quotes:       []Quote{{Open: '\'', Close: '\''}, {Open: '"', Close: '"', Names: true}, {Open: '`', Close: '`', Names: true}, {Open: '[', Close: ']', Names: true}},
		LineComments: []LineComment{{Start: "--"}},
		Compound:     compound,
	}
	postgres = Syntax{
		Quotes:       []Quote{{Open: '\'', Close: '\''}, {Open: '\'', Close: '\'', Prefix: "e", Backslash: true}, {Open: '"', Close: '"', Names: true}},
		LineComments: []LineComment{{Start: "--", Return: true}},
		DollarQuotes: true, NestedComments: true,
		Compound: []string{"procedure", "function"},
	}
)

// In the texts, | marks the cursor. An empty want means that nothing may run.
func TestAt(t *testing.T) {
	const procedure = "CREATE PROCEDURE p()\nBEGIN\n  IF 1 THEN\n    DELETE FROM a;\n  END IF;\n  SELECT CASE WHEN 1 THEN 2 END;\n  CASE x WHEN 1 THEN SELECT 1; END CASE;\n  WHILE 0 DO SELECT 1; END WHILE;\nEND"
	tests := []struct {
		name, text, want string
		syntax           Syntax
	}{
		{name: "only one", text: "sel|ect 1", want: "select 1"},
		{name: "first", text: "|select 1; select 2;", want: "select 1"},
		{name: "second", text: "select 1; se|lect 2;", want: "select 2"},
		{name: "on the semicolon", text: "select 1|; select 2", want: "select 1"},
		{name: "after the last semicolon", text: "select 1;|", want: "select 1"},
		{name: "spaces after it", text: "select 1;  | \nselect 2", want: "select 1"},
		{name: "several lines", text: "select 1;\nselect\n  2|\nfrom x;\nselect 3", want: "select\n  2\nfrom x"},
		{name: "indentation", text: "select 1;\n |  select 2;", want: "select 2"},
		{name: "right between two", text: "select 1;|select 2", want: "select 2"},
		{name: "indentation before several", text: " |  select 1; delete from t;", want: "select 1"},
		{name: "blank line inside", text: "select 1\n|\nfrom x;", want: "select 1\n\nfrom x"},

		{name: "blank line between", text: "select 1;\n|\ndelete from x;", want: ""},
		{name: "blank line at the end", text: "delete from x\n\n|", want: ""},
		{name: "empty", text: "|", want: ""},
		{name: "only a comment", text: "-- not|hing", want: ""},
		{name: "only semicolons", text: ";;|;", want: ""},

		{name: "comment above", text: "-- wh|y\nselect 1", want: "-- why\nselect 1"},
		{name: "comment further up", text: "-- no|te\n\ndelete from x", want: ""},
		{name: "comment behind the previous one", text: "select 1; -- do|ne\ndelete from x;", want: "select 1"},
		{name: "below a comment behind the previous one", text: "select 1; -- done\nsel|ect 2;", want: "select 2"},

		{name: "semicolon in a text", text: "select ';', 'it''s;' |", want: "select ';', 'it''s;'"},
		{name: "semicolon in names", syntax: mysql, text: "select \";\", `;` |", want: "select \";\", `;`"},
		{name: "semicolon in a name", text: "select \";\" |", want: "select \";\""},
		{name: "semicolon in comments", text: "select 1 -- a;b\n /* c;\nd */ + 1|", want: "select 1 -- a;b\n /* c;\nd */ + 1"},
		{name: "quote in a comment", text: "select 1 -- don't\n; select| 2", want: "select 2"},
		{name: "unfinished text", text: "select 'a; delete| from x", want: "select 'a; delete from x"},

		{name: "backslash", syntax: mysql, text: `select 'a\';b'|`, want: `select 'a\';b'`},
		{name: "backslash means nothing", syntax: sqlite, text: `select 'a\'; select 2|`, want: "select 2"},
		{name: "backslash at the very end", syntax: mysql, text: `select| 'a\`, want: `select 'a\`},
		{name: "hash", syntax: mysql, text: "select 1 # a;b|", want: "select 1"},
		{name: "two minuses", syntax: mysql, text: "select 5--3; select 2|", want: "select 2"},
		{name: "comment without a space", syntax: sqlite, text: "select 5--3; select 2|", want: "select 5"},
		{name: "brackets", syntax: sqlite, text: "select [a;b]|", want: "select [a;b]"},

		// Running the DELETE inside would be a disaster.
		{name: "inside a procedure", syntax: mysql, text: strings.Replace(procedure, "DELETE", "DEL|ETE", 1) + ";\nselect 2;", want: procedure},
		{name: "after a procedure", syntax: mysql, text: procedure + ";\nsel|ect 2;", want: "select 2"},
		{name: "procedure with a delimiter", syntax: mysql, text: "DELIMITER //\n" + strings.Replace(procedure, "DELETE", "DEL|ETE", 1) + "//\nDELIMITER ;\nselect 2;", want: procedure},
		{name: "delimiter made of letters", syntax: mysql, text: "delimiter $$\n" + procedure + "$$\ndelimiter ;\nselect 2|;", want: "select 2"},
		{name: "on the delimiter command", syntax: mysql, text: "DELI|MITER //\nselect 1//", want: ""},
		{name: "trigger", syntax: sqlite, text: "create temp trigger t after insert on a begin delete| from b; end; select 2", want: "create temp trigger t after insert on a begin delete from b; end"},
		{name: "trigger without a body", syntax: mysql, text: "create trigger t before insert on a for each row set x = 1; select| 2", want: "select 2"},
		{name: "dollars", syntax: postgres, text: "do $$ begin delete| from a; end $$; select 2", want: "do $$ begin delete from a; end $$"},
		{name: "after dollars", syntax: postgres, text: "do $$ begin delete from a; end $$; select| 2", want: "select 2"},
		{name: "dollars with a tag", syntax: postgres, text: "select $a$ ; $$ ; $b$ ; $a$|; select 2", want: "select $a$ ; $$ ; $b$ ; $a$"},
		{name: "a tag of other letters", syntax: postgres, text: "select $Ü_1$ ; $Ü_1$, 2|; select 2", want: "select $Ü_1$ ; $Ü_1$, 2"},
		{name: "dollars without an end", syntax: postgres, text: "do $$ begin; delete| from a;", want: "do $$ begin; delete from a;"},
		{name: "parameters are no tags", syntax: postgres, text: "select $1; select $2, $1|", want: "select $2, $1"},
		{name: "a parameter before a dollar", syntax: postgres, text: "select $1$; select $1$ + 2|", want: "select $1$ + 2"},
		{name: "dollars in a name", syntax: postgres, text: "select a$b$ from t; select b$b$|", want: "select b$b$"},
		{name: "dollars elsewhere", syntax: sqlite, text: "select $$; select 2| $$", want: "select 2 $$"},
		{name: "a comment in a comment", syntax: postgres, text: "select 1 /* a /* b; */ c; */ + 2|; select 3", want: "select 1 /* a /* b; */ c; */ + 2"},
		{name: "no comment in a comment", syntax: sqlite, text: "select 1 /* a /* b; */ c; select 3|", want: "select 3"},
		{name: "a comment that is open inside", syntax: postgres, text: "select 1 /* a /* b */; select 3|", want: "select 1"},
		{name: "backslash with an e", syntax: postgres, text: `select e'a\';b', E'\\'; select 2|`, want: "select 2"},
		{name: "backslash with an e, inside", syntax: postgres, text: `select E'a\';b'|`, want: `select E'a\';b'`},
		{name: "backslash after a name with an e", syntax: postgres, text: `select date'a\'; select 2|`, want: "select 2"},
		{name: "an e that is only a name", syntax: postgres, text: `select e; select e 'a\'; select 2|`, want: "select 2"},
		{name: "begin atomic", syntax: postgres, text: "create or replace function f() returns int begin atomic select case when true then 1 end; select| 2; end; select 3", want: "create or replace function f() returns int begin atomic select case when true then 1 end; select 2; end"},
		{name: "begin and end alone", syntax: postgres, text: "begin; delete| from x; end;", want: "delete from x"},
		{name: "a carriage return ends a comment", syntax: postgres, text: "select 1 -- a\r; select 2|", want: "select 2"},
		{name: "a carriage return in a comment", syntax: mysql, text: "select 1 -- a\r; select 2|", want: "select 1"},
		{name: "a text that goes on below", syntax: postgres, text: "select e'a' -- b\n /* c */ '\\'; d'|; select 2", want: "select e'a' -- b\n /* c */ '\\'; d'"},
		{name: "a text next to another", syntax: postgres, text: "select e'a' '\\'; select 2|", want: "select 2"},
		{name: "a plain text below another", syntax: postgres, text: "select 'a'\n'\\'; select 2|", want: "select 2"},

		// BEGIN and END can be names, and MySQL's and SQLite's users have such columns.
		{name: "a parameter called begin", syntax: mysql, text: "create procedure p(begin int, in begin int) select 1; delete| from t", want: "delete from t"},
		{name: "a column called end", syntax: mysql, text: "create procedure p() begin update t set end = 1 where end > 2 and end < 3; delete| from t; end; select 1", want: "create procedure p() begin update t set end = 1 where end > 2 and end < 3; delete from t; end"},
		{name: "a column called begin", syntax: sqlite, text: "create trigger x after insert on t begin select begin, a + begin from t order by begin; end; select 2|", want: "select 2"},
		{name: "a trigger called end", syntax: sqlite, text: "create trigger end after insert on t begin select 1; end; select| 2", want: "select 2"},
		{name: "a table called begin", syntax: sqlite, text: "create trigger x after insert on begin begin select 1; end; select| 2", want: "select 2"},
		{name: "end after a case", syntax: mysql, text: "create procedure p() begin select case when end then end else end end; select| 1; end; select 2", want: "create procedure p() begin select case when end then end else end end; select 1; end"},
		{name: "blocks where statements go", syntax: mysql, text: "create procedure p() a: begin if x then begin end; else begin select 1; end; end if; loop begin end; end loop; repeat begin end; until end end repeat; select| 1; end; select 2",
			want: "create procedure p() a: begin if x then begin end; else begin select 1; end; end if; loop begin end; end loop; repeat begin end; until end end repeat; select 1; end"},
		{name: "a delimiter and more", syntax: mysql, text: "delimiter // -- why\nselect 1; select 2// select| 3//", want: "select 3"},
		{name: "a delimiter in quotes", syntax: mysql, text: "delimiter ';;'\nselect 1; select 2;; select| 3;;", want: "select 3"},
		{name: "transactions are not compound", syntax: sqlite, text: "begin; delete| from x; end;", want: "delete from x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			syntaxes := []Syntax{tt.syntax}
			if tt.syntax.Quotes == nil {
				syntaxes = []Syntax{mysql, sqlite, postgres}
			}
			cursor := strings.Index(tt.text, "|")
			text := strings.Replace(tt.text, "|", "", 1)
			for _, syntax := range syntaxes {
				if got := At(text, cursor, syntax); got != tt.want {
					t.Errorf("got  %q\nwant %q", got, tt.want)
				}
			}
		})
	}
}

// In the texts, | marks the cursor.
func TestAround(t *testing.T) {
	for _, tt := range []struct{ text, before, after string }{
		{"select a; select us|ers from t; select b", " select us", " from t"},
		{"select | from t", "select ", " from t"},
		{"select `a|b` from t; x", "select `a", " from t"},
		{"select `a| from t; x", "select `a", " from t"},
		{"select 'it; |' from t", "select 'it; ", "' from t"},
		{"select ';', |", "select ';', ", ""},
		{"-- a;b\nselect |", "-- a;b\nselect ", ""},
		{"delimiter //\nselect 1; sel|ect 2// x", "\nselect 1; sel", " 2"},
		{"create procedure p() begin select 1; update |; end", " update ", ""}, // the inner statement counts here
		{"|", "", ""},
	} {
		cursor := strings.Index(tt.text, "|")
		before, after := Around(strings.Replace(tt.text, "|", "", 1), cursor, mysql)
		if before != tt.before || after != tt.after {
			t.Errorf("%q: %q and %q, want %q and %q", tt.text, before, after, tt.before, tt.after)
		}
	}
}

func TestTokensKnowUnfinishedQuotes(t *testing.T) {
	for text, want := range map[string]bool{"'a": true, "'a'": false, "'a\\'": true, "'": true, "/* a": true, "/* a */": false, "a": false} {
		tokens := Tokens(text, mysql)
		if len(tokens) != 1 || tokens[0].Open != want || tokens[0].End != len(text) {
			t.Errorf("%q: %+v", text, tokens)
		}
	}
}

func TestFirstWord(t *testing.T) {
	for text, want := range map[string]string{
		"SELECT 1": "select", "  /* a */ -- b\n Insert into x": "insert", "": "", "-- x": "", "(select 1)": "select", "update`t`": "update",
	} {
		if got := FirstWord(text, mysql); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// Whatever the text and the cursor, At must end, and return a piece of the text.
func FuzzAt(f *testing.F) {
	f.Add("select 1; -- x\n'a\\", 3)
	f.Add("\u0085", 1) // blank for Go, but not for databases
	f.Add("delimiter //\ncreate procedure begin end if // x", 9)
	f.Fuzz(func(t *testing.T, text string, cursor int) {
		for _, syntax := range []Syntax{mysql, sqlite, postgres, {}} {
			before, after := Around(text, cursor, syntax)
			if !strings.Contains(text, before) || !strings.HasSuffix(text, after) && !strings.Contains(text, after) {
				t.Errorf("Around(%q, %d) = %q, %q", text, cursor, before, after)
			}
			if got := At(text, cursor, syntax); !strings.Contains(text, got) || got != "" && strings.Trim(got, " \t\r\n\f\v") == "" {
				t.Errorf("At(%q, %d) = %q", text, cursor, got)
			}
		}
	})
}

// A saved file can hold a large dump, and Enter should still feel instant.
func TestLargeTextsAreFast(t *testing.T) {
	for name, line := range map[string]string{
		"statements": "insert into x values (1, 'some text', `y`); -- note\n",
		"one word":   "x", "comments": "/* a */", "no end": "select 'a' + ", "delimiters": ";",
		"dollars": "$$", "open comments": "/*", "tags": "$a", "different tags": "$a$b",
	} {
		text := strings.Repeat(line, (1<<20)/len(line)) + "*/"
		begin := time.Now()
		for _, syntax := range []Syntax{mysql, postgres} {
			At(text, len(text)/2, syntax)
			Around(text, len(text)/2, syntax)
		}
		if took := time.Since(begin); took > 500*time.Millisecond {
			t.Errorf("%s: 1 MB took %v", name, took)
		}
	}
}

// What PostgreSQL knows besides quotes has to be one piece too, whatever is in it.
func TestDollarsAndNestedComments(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8)) //nolint:gosec // only makes texts
	pieces := []string{"$$", "$a$", "$b$", "$1", "'", "\"", ";", " ", "x", "\n", "/*", "*/", "--", "é", "$", "e'", "\\"}
	text := func(size int, without ...string) string {
		var b strings.Builder
		for range random.IntN(size) {
			if piece := pieces[random.IntN(len(pieces))]; !slices.Contains(without, piece) {
				b.WriteString(piece)
			}
		}
		return b.String()
	}
	for range 20_000 {
		inside := strings.ReplaceAll(text(12), "$a$", "")
		comment := text(12, "/*", "*/")
		nested := "/*" + comment + "/*" + comment + "*/" + comment + "*/"
		if strings.Contains(inside, "$a$") || strings.HasSuffix(inside, "$a") || strings.Count(nested, "*/") != 2 || strings.Count(nested, "/*") != 2 {
			continue // the pieces made another one together
		}
		for kind, piece := range map[Kind]string{Quoted: "$a$" + inside + "$a$", Comment: nested} {
			statement := "select 1 " + piece + " + 1"
			if got := At(statement+"; select 2", 3, postgres); got != statement {
				t.Fatalf("got  %q\nwant %q", got, statement)
			}
			if tokens := Tokens(piece, postgres); len(tokens) != 1 || tokens[0].Kind != kind || tokens[0].Open {
				t.Fatalf("%q: %+v", piece, tokens)
			}
		}
	}
}
