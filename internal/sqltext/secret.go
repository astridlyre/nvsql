package sqltext

import (
	"slices"
	"strings"
)

// CommonSecrets are parts of words that go with a password or a key in any database.
var CommonSecrets = []string{
	"password", "passwd", "passphrase", "passcode", "pwd", "secret", "credential", "token",
	"api_key", "apikey", "access_key", "accesskey", "private_key", "privatekey",
}

// Secret says whether a statement may contain a password: it has a word that
// goes with one, and a text that can be one. When in doubt, it does.
func Secret(statement string, syntax Syntax) bool {
	word, text := secrets(statement, syntax)
	return word && text
}

func secrets(statement string, syntax Syntax) (word, text bool) {
	tells := func(piece string) bool {
		piece = strings.ToLower(piece)
		return slices.ContainsFunc(syntax.Secret, func(s string) bool {
			if whole, ok := strings.CutPrefix(s, "="); ok {
				return piece == whole
			}
			return strings.Contains(piece, s)
		})
	}
	for _, t := range Tokens(statement, syntax) {
		piece := statement[t.Start:t.End]
		switch {
		case t.Kind == Live:
			w, x := secrets(piece[len(syntax.LiveComment):], syntax)
			word, text = word || w, text || x
		case t.Kind == Comment && tells(piece): // it could say anything
			return true, true
		case t.Kind == Quoted && piece[0] == '$' && tells(piece): // code, most likely
			return true, true
		case t.Kind == Quoted && !nameQuote(piece[0], syntax):
			text = true
		case t.Kind == Quoted, t.Kind == Word:
			word = word || tells(piece)
		}
	}
	return word, text
}
