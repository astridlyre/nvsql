package sqltext

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestPieces(t *testing.T) {
	syntax := Syntax{
		Quotes: []Quote{{Open: '\'', Close: '\''}}, LineComments: []LineComment{{Start: "--"}}, Compound: []string{"procedure"}, DelimiterCommand: true,
	}
	for _, tt := range []struct {
		text string
		want []string
	}{
		{"begin;\nupdate a set b = 'x;y';\n\nselect 1;\ncommit;\n", []string{"begin", "update a set b = 'x;y'", "select 1", "commit"}},
		{"select 1; select 2", []string{"select 1", "select 2"}},
		{"select 1", []string{"select 1"}},
		{"  \n-- nothing\n;;", nil},
		{"-- why\nselect 1; -- because\nselect 2;", []string{"-- why\nselect 1", "select 2"}},
		{"delimiter //\ncreate procedure p() begin select 1; select 2; end//\ndelimiter ;\ncall p();", []string{"create procedure p() begin select 1; select 2; end", "call p()"}},
	} {
		var got []string
		for _, piece := range Pieces(tt.text, syntax) {
			got = append(got, piece.Text)
			if !strings.HasPrefix(tt.text[piece.Start:], piece.Text) {
				t.Errorf("%q: %q is not at %d", tt.text, piece.Text, piece.Start)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: %q, want %q", tt.text, got, tt.want)
		}
	}
}

// MySQL runs what is in /*! */, and dumps are full of it.
func TestLiveComments(t *testing.T) {
	text := "/*!40014 SET CHECKS=0 */;\n/* only words */;\nselect 1; /*!40000 ALTER TABLE a DISABLE KEYS */;\n" +
		"create table t (id int)\n/*!50100 PARTITION BY HASH (id) */ -- done\n;\n"
	want := []string{"/*!40014 SET CHECKS=0 */", "select 1", "/*!40000 ALTER TABLE a DISABLE KEYS */", "create table t (id int)\n/*!50100 PARTITION BY HASH (id) */"}
	var got []string
	for _, piece := range Pieces(text, mysql) {
		got = append(got, piece.Text)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := At(text, strings.Index(text, "create"), mysql); got != want[3] {
		t.Errorf("under the cursor: %q", got)
	}
	if got := Bare(want[3]+" -- x\n;", mysql); got != want[3] {
		t.Errorf("bare: %q", got)
	}
	if got := OneLine("drop /* why */ table /*! if exists */ t", mysql); got != "drop table /*! if exists */ t" {
		t.Errorf("one line: %q", got)
	}
	for text, want := range map[string]string{"/*!40014 SET x */": "set", "/*!drop table a*/": "drop", "/* a */ /*! */ b": "b", "/*!50003 */": ""} {
		if got := FirstWord(text, mysql); got != want {
			t.Errorf("first word of %q: %q, want %q", text, got, want)
		}
	}
	if got := Pieces("/*! x */;", sqlite); got != nil {
		t.Errorf("SQLite runs no comments: %+v", got)
	}
}

// Whatever belongs to no statement must be nothing: a blank, a comment, or what
// ends a statement. Leaving out anything else would go unnoticed.
func TestPiecesLeaveNothingOut(t *testing.T) {
	random := rand.New(rand.NewPCG(6, 1)) //nolint:gosec // only makes up text
	parts := []string{"select 1", ";", ";", "\n", "\n\n", " ", "-- c\n", "/* c; */", "/*!50100 run; me */", "/*!1 x */;", "'a;b'", "`n`", "begin", "end", "create procedure p()", "(", "x"}
	for range 30000 {
		var b strings.Builder
		for range 1 + random.IntN(10) {
			b.WriteString(parts[random.IntN(len(parts))])
		}
		text, at := b.String(), 0
		check := func(left string) {
			for _, token := range Tokens(left, mysql) {
				if piece := left[token.Start:token.End]; token.Kind != Blank && piece != ";" && (token.Kind != Comment || strings.HasPrefix(piece, "/*!")) {
					t.Fatalf("%q leaves out %q", text, piece)
				}
			}
		}
		for _, piece := range Pieces(text, mysql) {
			check(text[at:piece.Start])
			at = piece.Start + len(piece.Text)
		}
		check(text[at:])
	}
}

func TestClosed(t *testing.T) {
	for text, want := range map[string]string{
		"select 1": "select 1;", "select 1;": "select 1;", "select 1 ; -- x": "select 1 ; -- x", "a; b\n": "a; b;\n",
		"select 1 -- x\n": "select 1; -- x\n", "-- only words": "-- only words", "": "",
		"delimiter $$\ncreate procedure p() begin end$$\ndelimiter ;\n": "delimiter $$\ncreate procedure p() begin end$$\ndelimiter ;\n",
	} {
		if got := Closed(text, mysql); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
