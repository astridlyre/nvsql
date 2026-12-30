// Package match finds and ranks texts by a few letters of them.
package match

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"flat9.dev/nvsql/internal/grid"
)

// Pattern is what someone typed to find something.
type Pattern struct{ pieces []string }

// Rank says how well something fits. The lowest is the best.
type Rank int

// These are for one word of a pattern. A name is made of letters, digits and _,
// and has parts, such as "order" and "items" in order_items or orderItems.
const (
	Whole    Rank = iota // it is a name
	Start                // a name starts with it
	Part                 // a part of a name does
	Inside               // it is anywhere else
	Initials             // its letters start parts of a name, or follow such letters
	missing
)

// Parse reads a pattern. Its words can be anywhere in a text, in any order. As in
// a search, one without capitals finds them too.
func Parse(text string) Pattern { return Pattern{strings.Fields(text)} }

// Empty says whether there is nothing to look for, so that everything fits.
func (p Pattern) Empty() bool { return len(p.pieces) == 0 }

// Rank says how well some texts about one thing fit, the most important first.
// Each word has to be in one of them.
func (p Pattern) Rank(texts ...string) (Rank, bool) {
	total := Rank(0)
	for _, piece := range p.pieces {
		best := missing * Rank(len(texts)+1)
		for i, text := range texts {
			if missing*Rank(i) >= best { // no other can be better
				break
			}
			if rank := rankOf(text, piece); rank < missing {
				best = min(best, missing*Rank(i)+rank)
			}
		}
		if best >= missing*Rank(len(texts)) {
			return 0, false
		}
		total += best
	}
	return total, true
}

// Spans are the places in a text that fit, in order and apart from each other.
// Words that aren't in it don't matter.
func (p Pattern) Spans(text string) [][2]int {
	var found [][2]int
	for _, piece := range p.pieces {
		at := len(found)
		for from := 0; ; {
			begin, end := find(text, piece, from)
			if begin < 0 {
				break
			}
			found, from = append(found, [2]int{begin, end}), end
		}
		if len(found) == at {
			found = append(found, findInitials(text, piece)...)
		}
	}
	slices.SortFunc(found, func(a, b [2]int) int { return a[0] - b[0] })
	var apart [][2]int
	for _, span := range found {
		if last := len(apart) - 1; last >= 0 && span[0] <= apart[last][1] {
			apart[last][1] = max(apart[last][1], span[1])
			continue
		}
		apart = append(apart, span)
	}
	return apart
}

func find(text, piece string, from int) (begin, end int) {
	begin, end = grid.Find(text[from:], piece)
	if begin < 0 {
		return -1, -1
	}
	return from + begin, from + end
}

// mostRanked is how many of the places in one text decide how well it fits. In a
// long one a single letter is nearly everywhere.
const mostRanked = 32

func rankOf(text, piece string) Rank {
	if lacks(text, piece) {
		return missing
	}
	best := missing
	for from, ranked := 0, 0; best > Whole && ranked < mostRanked; ranked++ {
		begin, end := find(text, piece, from)
		if begin < 0 {
			break
		}
		best = min(best, rankAt(text, begin, end))
		_, size := utf8.DecodeRuneInString(text[begin:])
		from = begin + size
	}
	if best == missing && findInitials(text, piece) != nil {
		return Initials
	}
	return best
}

// lacks says whether a text surely doesn't have the letters of a piece in their
// order, so that it can't fit in any way. Most texts don't, and this is quicker than
// to look for each way. Beyond ASCII it isn't sure, because of letters such as the
// Kelvin sign, whose small letter is a plain k.
func lacks(text, piece string) bool {
	found := 0
	for i := 0; i < len(text) && found < len(piece); i++ {
		if text[i] >= utf8.RuneSelf {
			return false
		}
		if lower(text[i]) == lower(piece[found]) {
			found++
		}
	}
	return found < len(piece)
}

func lower(b byte) byte {
	if 'A' <= b && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

func rankAt(text string, begin, end int) Rank {
	before, _ := utf8.DecodeLastRuneInString(text[:begin])
	first, _ := utf8.DecodeRuneInString(text[begin:])
	last, _ := utf8.DecodeLastRuneInString(text[:end])
	after, _ := utf8.DecodeRuneInString(text[end:])
	begins := begin == 0 || !inName(before) || !inName(first)
	switch {
	case begins && (end == len(text) || !inName(last) || !inName(after)):
		return Whole
	case begins:
		return Start
	case startsPart(before, first):
		return Part
	}
	return Inside
}

func inName(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// startsPart says whether a letter starts a part of a name, by the one before.
func startsPart(before, r rune) bool {
	return r != '_' && inName(r) && (!inName(before) || before == '_' || unicode.IsUpper(r) && !unicode.IsUpper(before))
}

// longestName is where we stop looking for the letters of a pattern, in bytes.
const longestName = 128

// findInitials finds "oi" or "ordit" in order_items: each letter follows the one
// before, or starts one of the next parts of the name.
func findInitials(text, piece string) [][2]int {
	exact := strings.ContainsFunc(piece, unicode.IsUpper)
	same := func(got, want rune) bool { return got == want || !exact && unicode.ToLower(got) == want }
	first, size := utf8.DecodeRuneInString(piece)
	if size == len(piece) || !inName(first) {
		return nil
	}
	before := rune(0)
	for at, r := range text {
		if same(r, first) && (at == 0 || startsPart(before, r)) {
			if spans := follow(text[at:min(at+longestName, len(text))], piece, same); spans != nil {
				for i := range spans {
					spans[i][0], spans[i][1] = spans[i][0]+at, spans[i][1]+at
				}
				return spans
			}
		}
		before = r
	}
	return nil
}

// follow matches a piece from the start of a name. It always takes the next letter
// if it can, so what it finds for a piece is found without its last letter too.
func follow(name, piece string, same func(got, want rune) bool) [][2]int {
	var spans [][2]int
	before, end := rune(0), -1 // of the last match
	want, size := utf8.DecodeRuneInString(piece)
	for at, r := range name {
		if at > 0 && !inName(r) {
			break
		}
		width := utf8.RuneLen(r)
		if at+max(width, 1) > len(name) {
			break
		}
		if same(r, want) && (at == 0 || at == end || startsPart(before, r)) {
			if at == end {
				spans[len(spans)-1][1] = at + width
			} else {
				spans = append(spans, [2]int{at, at + width})
			}
			end = at + width
			if piece = piece[size:]; piece == "" {
				return spans
			}
			want, size = utf8.DecodeRuneInString(piece)
		}
		before = r
	}
	return nil
}
