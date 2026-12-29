package theme

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func palette(n uint32) Color { return Color{Kind: Palette, Value: n} }
func rgb(n uint32) Color     { return Color{Kind: RGB, Value: n} }

func TestParse(t *testing.T) {
	got, err := Parse([]byte(`
		foreground = "#cdd6f4"
		background = "#1e1e2e"
		accent = "#FA0"
		selection = "blue"
		number = 208
		string = "bright_green"
		keyword = { fg = "#cba6f7", bg = 0, bold = true, italic = true, underline = true }
		comment = {}
	`))
	if err != nil {
		t.Fatal(err)
	}
	want := Theme{Foreground: rgb(0xcdd6f4), Background: rgb(0x1e1e2e), Looks: map[Role]Look{
		Accent:    {Foreground: rgb(0xffaa00), Background: palette(3), Bold: true},
		Selection: {Foreground: palette(4), Reverse: true}, // a colour alone keeps the rest
		Number:    {Foreground: palette(208)},
		String:    {Foreground: palette(10)},
		Keyword:   {Foreground: rgb(0xcba6f7), Background: palette(0), Bold: true, Italic: true, Underline: true},
		Comment:   {}, // a table replaces everything
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseReportsEveryProblem(t *testing.T) {
	_, err := Parse([]byte("acent = 1\naccent = \"#12\"\nmuted = 256\nkeyword = {fg = \"pink\", blink = true}\nstring = {bold = 1}\nbackground = \"red\"\nnumber = true"))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{`"acent"`, `accent: `, "#12", "muted: ", "256", "keyword: ", `"pink"`, `"blink"`, "string: bold", "background: ", "#rrggbb", "number: "} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("does not mention %s:\n%v", want, err)
		}
	}
	if _, err := Parse([]byte("a = = 1")); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("syntax error: %v", err)
	}
}

func TestDefaultsApplyWhereTheThemeIsSilent(t *testing.T) {
	theme := Theme{Looks: map[Role]Look{Accent: {Bold: true}}}
	if got := theme.Look(Accent); got != (Look{Bold: true}) {
		t.Errorf("accent = %+v", got)
	}
	if got := theme.Look(Selection); got != (Look{Reverse: true}) {
		t.Errorf("selection = %+v", got)
	}
}

// Exact colours by default would clash with somebody's terminal.
func TestDefaultsFollowTheTerminal(t *testing.T) {
	seen := map[Role]bool{}
	groups := map[string]Role{}
	for _, info := range Roles {
		for _, color := range []Color{info.Default.Foreground, info.Default.Background} {
			if color.Kind == RGB || color.Value > 15 {
				t.Errorf("%s has the fixed colour %+v", info.Role, color)
			}
		}
		if seen[info.Role] || info.Help == "" {
			t.Errorf("%s is there twice or lacks a description", info.Role)
		}
		seen[info.Role] = true
		for _, group := range info.Groups {
			if other, taken := groups[group]; taken {
				t.Errorf("%s belongs to both %s and %s", group, other, info.Role)
			}
			groups[group] = info.Role
		}
	}
	if len(seen) != 17 {
		t.Errorf("%d roles, want 17", len(seen))
	}
}

func TestGroups(t *testing.T) {
	theme := Theme{Looks: map[Role]Look{
		Keyword: {Foreground: rgb(0x0000ff), Background: palette(3), Bold: true}, Comment: {Faint: true, Italic: true, Underline: true, Reverse: true},
	}}
	groups := theme.Groups()
	for name, want := range map[string]map[string]any{
		"Statement": {"fg": "#0000ff", "ctermbg": 3, "bold": true},
		"Comment":   {"dim": true, "italic": true, "underline": true, "reverse": true},
		"String":    {"ctermfg": 2},
	} {
		if !reflect.DeepEqual(groups[name], want) {
			t.Errorf("%s = %v, want %v", name, groups[name], want)
		}
	}
}

func TestDocumentation(t *testing.T) {
	text, err := os.ReadFile("../../docs/theme.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range Roles {
		if !strings.Contains(string(text), "| `"+string(info.Role)+"` | "+info.Help+" |") {
			t.Errorf("docs/theme.md does not describe %s as %q", info.Role, info.Help)
		}
	}
	// The example must work.
	_, example, _ := strings.Cut(string(text), "```toml\n")
	example, _, _ = strings.Cut(example, "```")
	if theme, err := Parse([]byte(example)); err != nil || len(theme.Looks) == 0 {
		t.Errorf("example: %+v, %v", theme, err)
	}
}
