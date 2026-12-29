package config

import (
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/keymap"
)

func TestKeys(t *testing.T) {
	got, err := Parse([]byte("[keys]\n\"copy value\" = \"Y\"\nquit = [\"Q\", \"ctrl+x\"]\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := keymap.Change(keymap.Default, map[string][]string{"copy value": {"Y"}, "quit": {"Q", "ctrl+x"}})
	if !reflect.DeepEqual(got.Keymap, want) || reflect.DeepEqual(got.Keymap, keymap.Default) {
		t.Error("not the keys of the file")
	}
	if got, err := Parse(nil, nil); err != nil || !reflect.DeepEqual(got.Keymap, keymap.Default) {
		t.Errorf("without a file: %v", err)
	}
}

func TestBrokenKeys(t *testing.T) {
	_, err := Parse([]byte("themes = 1\n[keys]\n\"copy value\" = 3\nquit = [\"Q\", 4]\nnope = \"x\"\nback = \"n\"\n"), nil)
	if err == nil {
		t.Fatal("accepted")
	}
	for _, want := range []string{
		`unknown setting "themes"`,
		`keys: "copy value" must be a key in quotes, or a list of them`,
		`keys: "quit" must be a key in quotes, or a list of them`,
		`keys: there is no action "nope"`,
		`keys: "back" and "find next" can't both be "n"`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is missing from:\n%v", want, err)
		}
	}
}
