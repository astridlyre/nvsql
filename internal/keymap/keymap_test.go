package keymap

import (
	"testing"

	"flat9.dev/nvsql/internal/app"
)

func TestLookup(t *testing.T) {
	tests := []struct {
		key    string
		want   app.Event
		wantOK bool
	}{
		{key: "q", want: app.Quit{}, wantOK: true},
		{key: "ctrl+c", want: app.Quit{}, wantOK: true},
		{key: "Q"},
		{key: "x"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got, ok := Lookup(Default, tt.key)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("Lookup(%q) = %#v, %v; want %#v, %v", tt.key, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

// A key bound twice would silently use the first binding.
func TestDefaultHasNoDuplicateKeys(t *testing.T) {
	seen := map[string]string{}
	for _, binding := range Default {
		for _, key := range binding.Keys {
			if other, dup := seen[key]; dup {
				t.Errorf("%q is bound to both %q and %q", key, other, binding.Help)
			}
			seen[key] = binding.Help
		}
	}
}
