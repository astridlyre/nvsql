package sqltext

import (
	"reflect"
	"strings"
	"testing"
)

func TestPieces(t *testing.T) {
	syntax := Syntax{
		Quotes: []Quote{{Open: '\'', Close: '\''}}, LineComments: []LineComment{{Start: "--"}}, Compound: []string{"procedure"}, DelimiterCommand: true,
	}
	for _, tt := range []struct {
		text string
		want []string
	}{
		{"begin;\nupdate a set b = 'x;y';\n\nselect 1;\ncommit;\n", []string{"begin", "update a set b = 'x;y'", "select 1", "commit"}},
		{"select 1; select 2", []string{"select 1", "select 2"}},
		{"select 1", []string{"select 1"}},
		{"  \n-- nothing\n;;", nil},
		{"-- why\nselect 1; -- because\nselect 2;", []string{"-- why\nselect 1", "select 2"}},
		{"delimiter //\ncreate procedure p() begin select 1; select 2; end//\ndelimiter ;\ncall p();", []string{"create procedure p() begin select 1; select 2; end", "call p()"}},
	} {
		var got []string
		for _, piece := range Pieces(tt.text, syntax) {
			got = append(got, piece.Text)
			if !strings.HasPrefix(tt.text[piece.Start:], piece.Text) {
				t.Errorf("%q: %q is not at %d", tt.text, piece.Text, piece.Start)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: %q, want %q", tt.text, got, tt.want)
		}
	}
}
