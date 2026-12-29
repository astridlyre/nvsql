package db

import (
	"fmt"
	"io"
)

const hidden = "[hidden]"

// Secret is text that must not be shown. Every way of formatting it gives
// "[hidden]"; use Reveal to get at the text.
type Secret struct {
	// A pointer, because fmt can't call our methods on a Secret in someone
	// else's unexported field. It prints the address then, not the text.
	text *string
}

// NewSecret hides text.
func NewSecret(text string) Secret {
	if text == "" {
		return Secret{}
	}
	return Secret{text: &text}
}

// Reveal returns the hidden text.
func (s Secret) Reveal() string {
	if s.text == nil {
		return ""
	}
	return *s.text
}

// Format implements fmt.Formatter, which covers every verb.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, hidden) }

// MarshalText implements encoding.TextMarshaler, for JSON and logs.
func (s Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }
