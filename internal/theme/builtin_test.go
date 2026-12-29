package theme

import (
	"math"
	"testing"
)

func contrast(a, b Color) float64 {
	luminance := func(c Color) float64 {
		channel := func(shift uint32) float64 {
			v := float64(c.Value>>shift&0xff) / 255
			if v <= 0.03928 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(16) + 0.7152*channel(8) + 0.0722*channel(0)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// Both themes have to be complete, or the terminal's colours would show
// through, and easy to read. The limits are those of WCAG for normal text.
func TestBuiltInThemes(t *testing.T) {
	for _, name := range []string{"dark", "light"} {
		theme, ok := BuiltIn(name)
		if !ok || theme.Foreground.Kind != RGB || theme.Background.Kind != RGB {
			t.Fatalf("%s: %+v", name, theme)
		}
		if dark := contrast(theme.Background, rgb(0)) < contrast(theme.Background, rgb(0xffffff)); dark != (name == "dark") {
			t.Errorf("%s has the wrong background", name)
		}
		surface := theme.Look(Surface).Background
		for _, info := range Roles {
			look, named := theme.Looks[info.Role]
			if !named || look.Foreground.Kind != RGB || look.Background.Kind == Palette || look.Faint || look.Reverse {
				t.Errorf("%s: %s depends on the terminal: %+v", name, info.Role, look)
				continue
			}
			if info.Role == Line { // not text
				continue
			}
			limit := 4.5
			if info.Role == Comment { // meant to step back
				limit = 3
			}
			backgrounds := []Color{look.Background}
			if look.Background.Kind == Unset {
				backgrounds = []Color{theme.Background}
				if info.Role == Muted { // hints and NULL also appear there
					backgrounds = append(backgrounds, surface)
				}
			}
			for _, background := range backgrounds {
				if got := contrast(look.Foreground, background); got < limit {
					t.Errorf("%s: %s has a contrast of %.1f", name, info.Role, got)
				}
			}
		}
	}
	if theme, ok := BuiltIn("terminal"); !ok || theme.Looks != nil || theme.Background.Kind != Unset {
		t.Errorf("terminal: %+v, %v", theme, ok)
	}
	if _, ok := BuiltIn("mine.toml"); ok {
		t.Error("found a theme that isn't there")
	}
}

// Orange means one thing only.
func TestAccentStaysOutOfNeovim(t *testing.T) {
	theme, _ := BuiltIn("light")
	accent := theme.Look(Accent).group()["bg"]
	if accent == nil {
		t.Fatal("no accent")
	}
	for name, group := range theme.Groups() {
		if group["bg"] == accent || group["fg"] == accent {
			t.Errorf("%s has the accent", name)
		}
	}
}
