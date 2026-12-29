package sqltext

// Piece is one statement of a text, without what ends it.
type Piece struct {
	Text  string
	Start int // in the text
}

// Pieces returns all statements in a text, in order.
func Pieces(text string, syntax Syntax) []Piece {
	var pieces []Piece
	for _, s := range split(text, syntax) {
		pieces = append(pieces, Piece{Text: text[s.start:s.bodyEnd], Start: s.start})
	}
	return pieces
}

// Closed adds the delimiter that the last statement of a text lacks. Without it,
// whatever is written below would become a part of that.
func Closed(text string, syntax Syntax) string {
	pieces := Pieces(text, syntax)
	if len(pieces) == 0 {
		return text
	}
	last := pieces[len(pieces)-1]
	end := last.Start + len(last.Text)
	for _, t := range Tokens(text[end:], syntax) {
		if t.Kind != Blank && t.Kind != Comment {
			return text // it has one, whatever it is
		}
	}
	return text[:end] + ";" + text[end:]
}
