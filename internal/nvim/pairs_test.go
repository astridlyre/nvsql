package nvim

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func TestPairs(t *testing.T) {
	s := typing(t, builtIn, func(string) (int, []Suggestion) { return 0, nil })
	tests := []struct{ name, keys, want string }{
		{"brackets", "i([{x", "([{x}])"},
		{"quotes", "i'a", "'a'"},
		{"names", "i`a", "`a`"},
		{"typing the end too", "icount(x)", "count(x)"},
		{"typing on after it", "icount(x) + 1", "count(x) + 1"},
		{"a quote in a string", "i'it''s'", "'it''s'"},
		{"an escaped quote", `i'it\'s'`, `'it\'s'`},
		{"an apostrophe", "i-- don't (", "-- don't ("},
		{"a prefix", "ix'00ff'", "x'00ff'"},
		{"brackets in a string", "i':( ", "':( '"},
		{"another quote in a string", "i\"' ", "\"' \""},
		{"before a word", "ix<Esc>i(", "(x"},
		{"a quote before a word", "ix<Esc>i'", "'x"},
		{"the end of an unfinished string", "i'ab<Del>'", "'ab'"},
		{"a bracket that is missing", "i(a<Del>)", "(a)"},
		{"after a letter that isn't ASCII", "ié'", "é'"},
		{"backspace", "ia(<BS>b", "ab"},
		{"backspace on quotes", "ia '<BS>b", "a b"},
		{"backspace on something else", "i(a<BS>", "()"},
		{"enter", "ix (<CR>a", "x (\n  a\n)"},
		{"enter elsewhere", "i(a<CR>b", "(a\nb)"},
		{"replacing", "iabcd<Esc>0R('", "('cd"},
		{"replacing a sign", "ia;;;<Esc>0lR(", "a(;;"},
		{"replacing a bracket", "ia)b<Esc>0lR)x", "a)x"},
		{"a bracket before one in a string", "i')<Esc>i)", "'))'"},
		{"still in a string", `i'\'(`, `'\'(`},
		{"a quote before a quote", "i'a'<Esc>0i'", "''a'"},
		{"enter in quotes", "i'<CR>a", "'\na'"},
		{"backspace while replacing", "ia()b<Esc>0lR(<BS>x", "ax)b"},
		{"undo", "ia<Esc>a(b)<Esc>u", "a"},
		{"again", "i(a)<Esc>.", "(a(a))"},
		{"literally", "i<C-v>(", "("},
		{"over a selection", "iab<Esc>gh(c", "a(c)"},
	}
	for _, tt := range tests {
		s.Input("<Esc>:%d<CR>")
		s.hasText("")
		s.Input(tt.keys)
		wanted := false
		for range 60 {
			if wanted = s.buffer() == tt.want; wanted {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !wanted {
			t.Errorf("%s: %s\ngot  %q\nwant %q", tt.name, tt.keys, s.buffer(), tt.want)
		}
	}
}

// Whoever types the closing half too must get exactly what they typed.
func TestPairsAddNothingToCompleteSQL(t *testing.T) {
	s := typing(t, builtIn, func(string) (int, []Suggestion) { return 0, nil })
	seed := uint64(time.Now().UnixNano())
	random := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // only picks what to type
	var piece func(depth int) string
	piece = func(depth int) string {
		quote := []string{"'", "\"", "`"}[random.IntN(3)]
		pick := random.IntN(6)
		if depth > 3 {
			pick = min(pick, 3)
		}
		switch pick {
		case 0:
			return "ab"
		case 1:
			return " "
		case 2:
			return ", 1 + "
		case 3:
			inside := ""
			for range random.IntN(4) {
				inside += []string{"a", " ", "(", ")", "[", "}", quote + quote, "é"}[random.IntN(8)]
			}
			return " " + quote + inside + quote + " "
		default:
			ends := []string{"()", "[]", "{}"}[random.IntN(3)]
			inside := ""
			for range random.IntN(4) {
				inside += piece(depth + 1)
			}
			return ends[:1] + inside + ends[1:]
		}
	}
	for range 60 {
		text := "x"
		for range 4 {
			text += piece(0)
		}
		s.Input("<Esc>:%d<CR>")
		s.hasText("")
		s.Input("i" + text + "|")
		var got string
		for range 200 {
			if got = s.buffer(); strings.Contains(got, "|") {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if got != text+"|" {
			t.Fatalf("seed %d\ntyped %q\ngot   %q", seed, text+"|", got)
		}
	}
}

// A field of a snippet is selected, and typing a quote replaces it.
func TestPairsInFields(t *testing.T) {
	s := typing(t, builtIn, func(text string) (int, []Suggestion) {
		if !strings.HasPrefix(text, "u|") {
			return 0, nil
		}
		return 1, []Suggestion{{Label: "users …", Match: "users", Insert: "users (${1:<a>}, ${2:<b>});$0", Kind: "snippet"}}
	})
	s.Input("u")
	s.sees("snippet")
	for _, keys := range []string{"<C-y>", "'", "2024-01-01", "'", "<C-j>", "now(", "<C-j>", " -- done"} {
		s.Input(keys)
		time.Sleep(100 * time.Millisecond)
	}
	s.hasText("users ('2024-01-01', now()); -- done")
}
