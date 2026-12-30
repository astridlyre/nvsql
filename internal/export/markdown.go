package export

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// widestPadded is how far cells are lined up. One long text must not fill every
// other row with spaces.
const widestPadded = 40

// longestMeasured keeps the cost of a huge value down. More bytes than this are
// surely wider than widestPadded.
const longestMeasured = 2048

// Markdown writes rows as a table, as GitHub and others read it. The columns line
// up, so that it also reads well as it is. Cells can't hold everything: spaces at
// their ends get lost, and lines end with <br>.
func Markdown(columns []string, rows [][]db.Value) string {
	table := make([][]cell, 1, len(rows)+1)
	widths := make([]int, len(columns))
	add := func(i int, text string) cell {
		c := cell{text: markdownCell(text), width: widestPadded}
		if len(c.text) < longestMeasured {
			c.width = ansi.StringWidth(c.text)
		}
		widths[i] = max(widths[i], 3, min(c.width, widestPadded))
		return c
	}
	for i, name := range columns {
		table[0] = append(table[0], add(i, name))
	}
	for _, row := range rows {
		cells := make([]cell, len(row))
		for i, value := range row {
			cells[i] = add(i, grid.Whole(value))
		}
		table = append(table, cells)
	}

	numbers := make([]bool, len(columns))
	for i := range columns {
		numbers[i] = isNumeric(rows, i)
	}
	lines := make([]string, 0, len(table)+1)
	for i, cells := range table {
		lines = append(lines, markdownLine(cells, widths, numbers))
		if i == 0 {
			lines = append(lines, markdownRule(widths, numbers))
		}
	}
	return strings.Join(lines, "\n")
}

// cell is a text ready for the table, and how wide it is.
type cell struct {
	text  string
	width int
}

func markdownLine(cells []cell, widths []int, numbers []bool) string {
	var line strings.Builder
	line.WriteString("|")
	for i, c := range cells {
		padding := strings.Repeat(" ", max(widths[i]-c.width, 0))
		if numbers[i] {
			fmt.Fprintf(&line, " %s%s |", padding, c.text)
		} else {
			fmt.Fprintf(&line, " %s%s |", c.text, padding)
		}
	}
	return line.String()
}

// markdownRule is the line below the names. A colon puts a column to the right.
func markdownRule(widths []int, numbers []bool) string {
	cells := make([]string, len(widths))
	for i, width := range widths {
		cells[i] = strings.Repeat("-", width)
		if numbers[i] {
			cells[i] = cells[i][1:] + ":"
		}
	}
	return "| " + strings.Join(cells, " | ") + " |"
}

func isNumeric(rows [][]db.Value, column int) bool {
	found := false
	for _, row := range rows {
		switch row[column].Kind {
		case db.Number:
			found = true
		case db.Null:
		case db.Text, db.Binary:
			return false
		}
	}
	return found
}

// entity is what Markdown reads as another character, such as &lt;.
var entity = regexp.MustCompile(`^&#?[0-9A-Za-z]+;`)

// address is one that Markdown makes a link of. A backslash would become a part of
// it.
var address = regexp.MustCompile(`(?:^|[^\pL])(https?://[^\s<|\x60]+)|(?:^|[\s(])(www\.[^\s<|\x60]+)`)

// markdownCell writes a text so that it reads the same once it is a table. It
// touches only what would mean something there.
func markdownCell(text string) string {
	if !strings.ContainsAny(text, "\\|`*~_<]&\r\n") {
		return text
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var cell strings.Builder
	cell.Grow(len(text) + len(text)/16)
	var links [][]int
	if strings.Contains(text, "://") || strings.Contains(text, "www.") { // the search is slow
		links = address.FindAllStringSubmatchIndex(text, -1)
	}
	before := ' '
	for i, r := range text {
		size := utf8.RuneLen(r)
		if r == utf8.RuneError {
			_, size = utf8.DecodeRuneInString(text[i:])
		}
		after, _ := utf8.DecodeRuneInString(text[i+size:])
		for len(links) > 0 && links[0][1] <= i {
			links = links[1:]
		}
		inLink, special := len(links) > 0 && max(links[0][2], links[0][4]) <= i, false
		switch r {
		case '\n', '\r':
			cell.WriteString("<br>")
			before = r
			continue
		case '|', '`', '*', '~':
			special = true
		case '\\':
			special = after == '\n' || after == '\r' || after < utf8.RuneSelf && (unicode.IsPunct(after) || unicode.IsSymbol(after))
		case '_': // not inside a word, as in created_at
			special = !isWord(before) || !isWord(after)
		case '<':
			special = after == '/' || after == '!' || after == '?' || unicode.IsLetter(after)
		case ']':
			special = after == '('
		case '&':
			special = entity.MatchString(text[i:])
		}
		if special && !inLink {
			cell.WriteByte('\\')
		}
		cell.WriteString(text[i : i+size])
		before = r
	}
	return cell.String()
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
