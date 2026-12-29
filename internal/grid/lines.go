package grid

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/db"
)

// maxJSON is the most JSON we lay out, in bytes. More would take too long.
const maxJSON = 1 << 20

// Laid lays out a whole value for reading, but not much more than the given
// number of bytes. JSON gets one thing per line. It is not safe to print; Lines
// takes care of that.
func Laid(value db.Value, limit int) (text string, cut bool) {
	switch value.Kind {
	case db.Null:
		return "NULL", false
	case db.Binary:
		bytes := clip(value.Text, max(limit/2-1, 0)) // two digits for each, after 0x
		return "0x" + hex.EncodeToString([]byte(bytes)), len(bytes) < len(value.Text)
	case db.Text, db.Number:
	}
	text = indented(value.Text)
	if len(text) <= limit {
		return text, false
	}
	end := limit
	for back := 0; back < utf8.UTFMax && end > 0 && !utf8.RuneStart(text[end]); back++ {
		end--
	}
	return text[:end], true
}

// indented lays out a JSON object or array, and leaves any other text alone.
// Only the blanks between things change, never the things.
func indented(text string) string {
	trimmed := strings.TrimSpace(clip(text, maxJSON+1))
	if len(text) > maxJSON || trimmed == "" || trimmed[0] != '{' && trimmed[0] != '[' {
		return text
	}
	var laid bytes.Buffer
	if json.Indent(&laid, []byte(trimmed), "", "  ") != nil {
		return text
	}
	return laid.String()
}

// Lines breaks text into lines of at most width cells that are safe to print,
// preferably after a space. Nothing is left out; a tab becomes spaces.
func Lines(text string, width int) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.ReplaceAll(strings.TrimSuffix(line, "\r"), "\t", "    ")
		lines = append(lines, wrap(Clean(line), max(width, 1))...)
	}
	return lines
}

func wrap(text string, width int) []string {
	var lines []string
	start, used := 0, 0
	space, usedAtSpace := 0, 0 // after the last one on this line
	for at := 0; at < len(text); {
		size, cells := letter(text[at:])
		if used+cells > width && at > start {
			if text[at] != ' ' && usedAtSpace > width/2 { // else the line would be nearly empty
				lines, start, used = append(lines, text[start:space]), space, used-usedAtSpace
			} else {
				lines, start, used = append(lines, text[start:at]), at, 0
			}
			space, usedAtSpace = start, 0
			continue
		}
		at, used = at+size, used+cells
		if text[at-1] == ' ' {
			space, usedAtSpace = at, used
		}
	}
	return append(lines, text[start:])
}

// letter measures the first letter of a text, which may be made of many parts.
func letter(text string) (size, cells int) {
	if text[0] < utf8.RuneSelf && (len(text) == 1 || text[1] < utf8.RuneSelf) {
		return 1, 1
	}
	cluster, cells := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
	return max(len(cluster), 1), cells
}
