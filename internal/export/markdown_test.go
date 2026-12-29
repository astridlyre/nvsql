package export

import (
	"math/rand/v2"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

func TestMarkdown(t *testing.T) {
	for _, tt := range []struct {
		name    string
		columns []string
		rows    [][]db.Value
		want    string
	}{
		{"lined up, numbers to the right", []string{"id", "name"}, [][]db.Value{{number("7"), text("日本")}, {number("1200"), text("Ada")}, {{}, {}}}, `
|   id | name |
| ---: | ---- |
|    7 | 日本 |
| 1200 | Ada  |
| NULL | NULL |`},
		{"narrow", []string{"a", ""}, [][]db.Value{{number("1"), text("")}}, `
|   a |     |
| --: | --- |
|   1 |     |`},
		{"numbers and texts mixed", []string{"a"}, [][]db.Value{{number("1")}, {text("x")}}, `
| a   |
| --- |
| 1   |
| x   |`},
		{"nothing but null is no number", []string{"a"}, [][]db.Value{{{}}}, `
| a    |
| ---- |
| NULL |`},
		{"what would end a cell or a line", []string{"a|b"}, [][]db.Value{{text("x|y")}, {text(`x\|y`)}, {text("1\n2\r\n3\r4")}}, `
| a\|b             |
| ---------------- |
| x\|y             |
| x\\\|y           |
| 1<br>2<br>3<br>4 |`},
		{"what Markdown would take for its own", []string{"created_at"}, [][]db.Value{{text("**b** _i_ `c`")}, {text("<b> a < b")}, {text("[x](y) ~z~")}, {text("&amp; R&D")}}, `
| created_at            |
| --------------------- |
| \*\*b\*\* \_i\_ \` + "`c\\`" + ` |
| \<b> a < b            |
| [x\](y) \~z\~         |
| \&amp; R&D            |`},
		{"addresses", []string{"a"}, [][]db.Value{{text("see https://x.org/~bob_/*a*?b=1&amp;c=2, *now*")}, {text(`{"at":"https://x.org/~a~"}`)}, {text("x://~a~")}}, `
| a                                        |
| ---------------------------------------- |
| see https://x.org/~bob_/*a*?b=1&amp;c=2, \*now\* |
| {"at":"https://x.org/~a~"}               |
| x://\~a\~                                |`},
		{"what it would not", []string{"a"}, [][]db.Value{{text(`["a", 1]`)}, {text(`C:\dir`)}}, `
| a        |
| -------- |
| ["a", 1] |
| C:\dir   |`},
		{"binary", []string{"a"}, [][]db.Value{{{Kind: db.Binary, Text: "\x00\xff"}}}, `
| a      |
| ------ |
| 0x00ff |`},
	} {
		if got := Markdown(tt.columns, tt.rows); got != strings.TrimPrefix(tt.want, "\n") {
			t.Errorf("%s:\n%s\nwant:%s", tt.name, got, tt.want)
		}
	}
}

// One long text must not fill every other row with spaces.
func TestMarkdownStaysSmall(t *testing.T) {
	rows := [][]db.Value{{text(strings.Repeat("x", 100_000))}}
	for range 999 {
		rows = append(rows, []db.Value{text("y")})
	}
	if got := Markdown([]string{"a"}, rows); len(got) > 200_000 {
		t.Errorf("%d bytes", len(got))
	}
}

// Whatever is in the values, the table keeps its shape.
func TestMarkdownKeepsItsShape(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	pieces := []string{"a", "|", `\`, "\n", "\r", "\t", " ", "`", "-", ":", "<", "日", "👍", "\x1b", "\u2028", "_", "é"}
	any := func() string {
		var value strings.Builder
		for range random.IntN(7) {
			value.WriteString(pieces[random.IntN(len(pieces))])
		}
		return value.String()
	}
	for range 3000 {
		width, columns, rows := 1+random.IntN(4), []string{}, [][]db.Value{}
		for range width {
			columns = append(columns, any())
		}
		for range random.IntN(5) {
			row := []db.Value{}
			for range width {
				row = append(row, text(any()))
			}
			rows = append(rows, row)
		}
		got := Markdown(columns, rows)
		lines := strings.Split(got, "\n")
		if len(lines) != len(rows)+2 || strings.Contains(got, "\r") {
			t.Fatalf("%q %q:\n%s", columns, rows, got)
		}
		for _, line := range lines {
			bars := 0
			for i := 0; i < len(line); i++ {
				switch line[i] {
				case '\\':
					i++
				case '|':
					bars++
				}
			}
			if bars != width+1 {
				t.Fatalf("%d bars for %d columns in %q", bars, width, line)
			}
		}
	}
}
