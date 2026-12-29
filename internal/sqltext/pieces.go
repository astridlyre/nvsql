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
