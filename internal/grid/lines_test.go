package grid

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
)

func TestLines(t *testing.T) {
	for _, tt := range []struct {
		text  string
		width int
		want  []string
	}{
		{"", 8, []string{""}},
		{"short", 8, []string{"short"}},
		{"exactly8", 8, []string{"exactly8"}},
		{"some words here", 8, []string{"some ", "words ", "here"}},
		{"a verylongword", 8, []string{"a verylo", "ngword"}}, // better than a nearly empty line
		{"  indented text", 10, []string{"  indented", " text"}},
		{"a\nb\r\n\nc\n", 8, []string{"a", "b", "", "c", ""}},
		{"日本日本日", 5, []string{"日本", "日本", "日"}},
		{"\tx", 8, []string{"    x"}},
		{"\x1b[2J\x07", 8, []string{"␛[2J␇"}},
		{"日", 1, []string{"日"}}, // can't be helped
	} {
		if got := Lines(tt.text, tt.width); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q in %d:\ngot  %q\nwant %q", tt.text, tt.width, got, tt.want)
		}
	}
}

// Nothing gets lost, whatever the text.
func TestLinesKeepEverything(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // only makes up text
	pieces := []string{"a", "word", " ", "  ", "日本", "👩‍👩‍👧‍👦", "é", "\x1b", "\xff", "{", "-", "\u202e", "e\u0301"}
	for range 5000 {
		var b strings.Builder
		for range random.IntN(30) {
			b.WriteString(pieces[random.IntN(len(pieces))])
		}
		text, width := b.String(), 2+random.IntN(12)
		lines := Lines(text, width)
		if got := strings.Join(lines, ""); got != Clean(text) {
			t.Fatalf("%q in %d became %q", text, width, lines)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("%q is wider than %d", line, width)
			}
		}
	}
}

func TestLaid(t *testing.T) {
	text := func(s string) db.Value { return db.Value{Kind: db.Text, Text: s} }
	for _, tt := range []struct {
		name  string
		value db.Value
		limit int
		want  string
		cut   bool
	}{
		{"null", db.Value{}, 100, "NULL", false},
		{"text", text("a\nb"), 100, "a\nb", false},
		{"a number", db.Value{Kind: db.Number, Text: "12.50"}, 100, "12.50", false},
		{"bytes", db.Value{Kind: db.Binary, Text: "\x00\xff"}, 100, "0x00ff", false},
		{"many bytes", db.Value{Kind: db.Binary, Text: "\x00\xff\x01\x02"}, 6, "0x00ff", true},
		{"an object", text(` {"b":1.10,"a":[1,{"c":null}],"e":{},"a":"x\u00e9 {"}`), 1000, `{
  "b": 1.10,
  "a": [
    1,
    {
      "c": null
    }
  ],
  "e": {},
  "a": "x\u00e9 {"
}`, false},
		{"nearly JSON", text(`{"a":1`), 100, `{"a":1`, false},
		{"a JSON text is only a text", text(`"a"`), 100, `"a"`, false},
		{"long", text("abcdef"), 4, "abcd", true},
		{"not within a letter", text("aéé"), 4, "aé", true},
		{"long JSON", text(`[1,2,3]`), 6, "[\n  1,", true},
	} {
		if got, cut := Laid(tt.value, tt.limit); got != tt.want || cut != tt.cut {
			t.Errorf("%s: %q, %v\nwant %q, %v", tt.name, got, cut, tt.want, tt.cut)
		}
	}
	if got, cut := Laid(text(strings.Repeat("\xff", 50)), 10); len(got) > 10 || len(got) < 7 || !cut || utf8.ValidString(got) {
		t.Errorf("broken text: %q", got)
	}
}
