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
				backgrounds = nil
				for _, pane := range tones {
					backgrounds = append(backgrounds, theme.Look(pane).Background)
				}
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

// tones are the roles that lie under a whole pane.
var tones = []Role{Panel, Query, Overlay}

// lab says where a colour is in CIELAB, where equal distances look about equal.
func lab(c Color) [3]float64 {
	linear := func(shift uint32) float64 {
		v := float64(c.Value>>shift&0xff) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b := linear(16), linear(8), linear(0)
	f := func(v float64) float64 {
		if v > 216.0/24389 {
			return math.Cbrt(v)
		}
		return (24389.0/27*v + 16) / 116
	}
	x, y, z := f((0.4124*r+0.3576*g+0.1805*b)/0.9505), f(0.2126*r+0.7152*g+0.0722*b), f((0.0193*r+0.1192*g+0.9505*b)/1.089)
	return [3]float64{116*y - 16, 500 * (x - y), 200 * (y - z)}
}

func distance(a, b Color) float64 {
	p, q := lab(a), lab(b)
	return math.Hypot(math.Hypot(p[0]-q[0], p[1]-q[1]), p[2]-q[2])
}

// The tones are quiet, but one has to see them, and what lies on top of them. A
// distance of about 2 is the least that people notice.
func TestTonesAreToldApart(t *testing.T) {
	if d := distance(rgb(0xffffff), rgb(0)); math.Abs(d-100) > 0.1 {
		t.Fatalf("white is %.1f from black", d)
	}
	for _, name := range []string{"dark", "light"} {
		theme, _ := BuiltIn(name)
		for i, tone := range tones {
			under := theme.Look(tone).Background
			if d := distance(under, theme.Background); d > 10 {
				t.Errorf("%s: %s is not quiet: %.1f", name, tone, d)
			}
			for _, other := range tones[i+1:] {
				if d := distance(under, theme.Look(other).Background); d < 3 {
					t.Errorf("%s: %s is only %.1f from %s", name, tone, d, other)
				}
			}
			on := []Role{Surface, Selection, Search, Notice, Error}
			if tone == Query {
				on = append(on, Popup, String)
			}
			for _, top := range on {
				if d := distance(under, theme.Look(top).Background); d < 3 {
					t.Errorf("%s: %s is only %.1f from %s", name, top, d, tone)
				}
			}
		}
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
