package sqltext

import (
	"strings"
	"testing"
	"time"
)

var (
	compound = []string{"procedure", "function", "trigger", "event"}
	mysql    = Syntax{
		Quotes:       []Quote{{'\'', '\'', true}, {'"', '"', true}, {'`', '`', false}},
		LineComments: []LineComment{{"--", true}, {"#", false}},
		Compound:     compound, DelimiterCommand: true,
	}
	sqlite = Syntax{
		Quotes:       []Quote{{'\'', '\'', false}, {'"', '"', false}, {'`', '`', false}, {'[', ']', false}},
		LineComments: []LineComment{{"--", false}},
		Compound:     compound,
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
		{name: "semicolon in names", text: "select \";\", `;` |", want: "select \";\", `;`"},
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
		{name: "transactions are not compound", syntax: sqlite, text: "begin; delete| from x; end;", want: "delete from x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			syntaxes := []Syntax{tt.syntax}
			if tt.syntax.Quotes == nil {
				syntaxes = []Syntax{mysql, sqlite}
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
	f.Add("delimiter //\ncreate procedure begin end if // x", 9)
	f.Fuzz(func(t *testing.T, text string, cursor int) {
		for _, syntax := range []Syntax{mysql, sqlite, {}} {
			if got := At(text, cursor, syntax); !strings.Contains(text, got) || got != strings.TrimSpace(got) && strings.TrimSpace(got) == "" {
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
	} {
		text := strings.Repeat(line, (1<<20)/len(line))
		begin := time.Now()
		At(text, len(text)/2, mysql)
		if took := time.Since(begin); took > 500*time.Millisecond {
			t.Errorf("%s: 1 MB took %v", name, took)
		}
	}
}
