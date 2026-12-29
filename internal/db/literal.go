package db

import (
	"encoding/hex"
	"regexp"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/sqltext"
)

// number is what every database reads as one. A value could claim to be one
// and still be something else, such as NaN.
var number = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)

// Literal writes a value so that it can stand in a statement, whatever is in it.
// It is false if we don't know how.
func Literal(value Value, syntax sqltext.Syntax) (string, bool) {
	switch value.Kind {
	case Null: // nothing is equal to it
		return "", false
	case Number:
		return value.Text, number.MatchString(value.Text)
	case Binary:
		return strings.Replace(syntax.Bytes, "<hex>", hex.EncodeToString([]byte(value.Text)), 1), syntax.Bytes != ""
	case Text:
	}
	at := slices.IndexFunc(syntax.Quotes, func(q sqltext.Quote) bool { return !q.Names })
	if at < 0 {
		return "", false
	}
	text := value.Text
	if syntax.Quotes[at].Backslash {
		text = strings.ReplaceAll(text, `\`, `\\`)
	}
	return syntax.Quotes[at].Around(text), true
}
