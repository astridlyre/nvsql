// Package theme says how things look, for the panes and Neovim alike. A theme
// gives looks to roles, such as "accent" or "keyword", rather than to widgets.
package theme

import (
	_ "embed" // for the built-in themes
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Theme gives looks to roles. In the zero value every role has its default look,
// which follows the terminal's palette.
type Theme struct {
	// Foreground and Background replace the terminal's own, if set.
	Foreground, Background Color
	Looks                  map[Role]Look // where they differ from the default
}

// Color is a number in the terminal's palette or an exact colour. The zero
// value means "leave it as it is".
type Color struct {
	Kind  ColorKind
	Value uint32 // 0 to 255, or 0xRRGGBB
}

// ColorKind says how to read a Color.
type ColorKind uint8

const (
	Unset ColorKind = iota
	Palette
	RGB
)

// Look is how text looks.
type Look struct {
	Foreground, Background                  Color
	Bold, Italic, Underline, Reverse, Faint bool
}

// Role is something that has a look of its own.
type Role string

const (
	Accent    Role = "accent"
	Muted     Role = "muted"
	Line      Role = "line"
	Panel     Role = "panel"
	Query     Role = "query"
	Overlay   Role = "overlay"
	Surface   Role = "surface"
	Header    Role = "header"
	Selection Role = "selection"
	Search    Role = "search"
	Popup     Role = "popup"
	Notice    Role = "notice"
	Error     Role = "error"
	Comment   Role = "comment"
	Keyword   Role = "keyword"
	String    Role = "string"
	Number    Role = "number"
	Type      Role = "type"
	Function  Role = "function"
	Operator  Role = "operator"
)

// RoleInfo describes a role.
type RoleInfo struct {
	Role    Role
	Default Look
	Help    string
	Groups  []string // the Neovim highlight groups that look like this
}

func fg(number uint32) Look { return Look{Foreground: Color{Kind: Palette, Value: number}} }

// Roles lists every role. Treat it as read-only. The defaults use the sixteen
// colours of the terminal's palette only, so that they always fit in.
var Roles = []RoleInfo{
	{Accent, Look{Foreground: Color{Palette, 0}, Background: Color{Palette, 3}, Bold: true}, "the connection you are on, and nothing else", nil},
	{Selection, Look{Reverse: true}, "the selected row, cell or text", []string{"Visual", "PmenuSel", "WildMenu", "QuickFixLine", "MatchParen"}},
	{Panel, Look{}, "the sidebar and the results", nil},
	{Query, Look{}, "the query pane", nil},
	{Overlay, Look{}, "what `q` closes, such as what `i` shows about a table", nil},
	{Surface, Look{}, "the bottom line, and the row the cursor is in", []string{"CursorLine", "ColorColumn"}},
	{Line, Look{Faint: true}, "the lines between panes with the same background, and in Neovim", []string{"WinSeparator"}},
	{Header, Look{Bold: true}, "headings, column names", []string{"Title", "Directory", "MoreMsg", "Question", "ModeMsg", "StatusLine", "CursorLineNr", "TabLineSel"}},
	{Muted, Look{Faint: true}, "quiet text: key hints, NULL, line numbers", []string{"LineNr", "NonText", "SpecialKey", "Whitespace", "EndOfBuffer", "StatusLineNC", "Folded", "FoldColumn", "SignColumn", "TabLine", "TabLineFill"}},
	{Search, Look{Foreground: Color{Palette, 0}, Background: Color{Palette, 6}}, "search matches", []string{"Search", "IncSearch", "CurSearch", "Substitute"}},
	{Popup, Look{Foreground: Color{Palette, 7}, Background: Color{Palette, 0}}, "completion menus", []string{"Pmenu", "PmenuSbar", "PmenuThumb", "NormalFloat"}},
	{Notice, fg(3), "messages that need attention", []string{"WarningMsg", "DiagnosticWarn"}},
	{Error, fg(1), "errors", []string{"ErrorMsg", "Error", "DiagnosticError"}},
	{Comment, Look{Faint: true, Italic: true}, "SQL comments", []string{"Comment"}},
	{Keyword, fg(5), "SQL keywords", []string{"Statement", "Keyword", "PreProc", "Special", "Label"}},
	{String, fg(2), "SQL texts", []string{"String", "Character", "Quote"}},
	{Number, fg(3), "SQL numbers and constants", []string{"Constant", "Number", "Float", "Boolean"}},
	{Type, fg(6), "SQL types", []string{"Type"}},
	{Function, fg(4), "SQL functions", []string{"Function"}},
	{Operator, Look{}, "operators and names", []string{"Operator", "Delimiter", "Identifier"}},
}

// BuiltIn returns a theme that comes with nvsql, by its name.
func BuiltIn(name string) (Theme, bool) {
	text, ok := builtIn[name]
	if !ok {
		return Theme{}, false
	}
	theme, err := Parse(text)
	if err != nil { // a test makes sure there is none
		panic(fmt.Sprintf("built-in theme %s: %v", name, err))
	}
	return theme, true
}

var (
	//go:embed dark.toml
	dark []byte
	//go:embed light.toml
	light []byte

	// builtIn has an empty one that leaves every colour to the terminal.
	builtIn = map[string][]byte{"dark": dark, "light": light, "terminal": nil}
)

// Example is a theme file to start from: the dark one.
var Example = `# Save this as ~/.config/nvsql/theme.toml, and put this line at the top of
# ~/.config/nvsql/config.toml:
#
#   theme = "theme.toml"

` + string(dark)

// Look returns the look of a role.
func (t Theme) Look(role Role) Look {
	if look, ok := t.Looks[role]; ok {
		return look
	}
	return defaultLook(role)
}

func defaultLook(role Role) Look {
	for _, info := range Roles {
		if info.Role == role {
			return info.Default
		}
	}
	return Look{}
}

// names are the colours every terminal's palette starts with.
var names = []string{
	"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"bright_black", "bright_red", "bright_green", "bright_yellow", "bright_blue", "bright_magenta", "bright_cyan", "bright_white",
}

// Parse reads a theme file. It reports every problem it finds.
func Parse(text []byte) (Theme, error) {
	var file map[string]any
	if err := toml.Unmarshal(text, &file); err != nil {
		var decode *toml.DecodeError
		if errors.As(err, &decode) {
			line, column := decode.Position()
			return Theme{}, fmt.Errorf("line %d, column %d: %w", line, column, err)
		}
		return Theme{}, err
	}

	theme := Theme{}
	base := map[string]*Color{"foreground": &theme.Foreground, "background": &theme.Background}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(file)) {
		value, role := file[key], Role(key)
		var err error
		switch target, isBase := base[key]; {
		case isBase:
			if *target, err = parseColor(value); err == nil && target.Kind != RGB {
				err = errors.New("must be an exact colour, like #rrggbb")
			}
		case slices.ContainsFunc(Roles, func(info RoleInfo) bool { return info.Role == role }):
			var look Look
			if look, err = parseLook(value, defaultLook(role)); err == nil {
				if theme.Looks == nil {
					theme.Looks = map[Role]Look{}
				}
				theme.Looks[role] = look
			}
		default:
			err = fmt.Errorf("unknown setting %q", key)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
	}
	if len(errs) > 0 {
		return Theme{}, errors.Join(errs...)
	}
	return theme, nil
}

// parseLook reads a colour, which changes only the foreground of the default
// look, or a table, which replaces the whole look.
func parseLook(value any, look Look) (Look, error) {
	settings, ok := value.(map[string]any)
	if !ok {
		var err error
		look.Foreground, err = parseColor(value)
		return look, err
	}

	look = Look{}
	colors := map[string]*Color{"fg": &look.Foreground, "bg": &look.Background}
	flags := map[string]*bool{
		"bold": &look.Bold, "italic": &look.Italic, "underline": &look.Underline, "reverse": &look.Reverse, "faint": &look.Faint,
	}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if target, ok := colors[key]; ok {
			var err error
			if *target, err = parseColor(settings[key]); err != nil {
				errs = append(errs, fmt.Errorf("%s %w", key, err))
			}
		} else if target, ok := flags[key]; ok {
			if *target, ok = settings[key].(bool); !ok {
				errs = append(errs, fmt.Errorf("%s must be true or false", key))
			}
		} else {
			errs = append(errs, fmt.Errorf("unknown setting %q", key))
		}
	}
	return look, errors.Join(errs...)
}

func parseColor(value any) (Color, error) {
	switch value := value.(type) {
	case int64:
		if value >= 0 && value <= 255 {
			return Color{Palette, uint32(value)}, nil
		}
	case string:
		if i := slices.Index(names, value); i >= 0 {
			return Color{Palette, uint32(i)}, nil
		}
		digits, ok := strings.CutPrefix(value, "#")
		if ok && len(digits) == 3 { // #fa0 is short for #ffaa00
			digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
		}
		if number, err := strconv.ParseUint(digits, 16, 32); ok && err == nil && len(digits) == 6 {
			return Color{RGB, uint32(number)}, nil
		}
	}
	return Color{}, fmt.Errorf("can't use %#v as a colour, want #rrggbb, 0 to 255, or a name like red or bright_red", value)
}

// Groups returns the Neovim highlight groups of a theme, as nvim_set_hl takes
// them.
func (t Theme) Groups() map[string]map[string]any {
	groups := map[string]map[string]any{}
	for _, info := range Roles {
		for _, name := range info.Groups {
			groups[name] = t.Look(info.Role).group()
		}
	}
	return groups
}

func (l Look) group() map[string]any {
	group := map[string]any{}
	for key, color := range map[string]Color{"fg": l.Foreground, "bg": l.Background} {
		switch color.Kind {
		case Palette:
			group["cterm"+key] = int(color.Value)
		case RGB:
			group[key] = fmt.Sprintf("#%06x", color.Value)
		case Unset:
		}
	}
	for key, on := range map[string]bool{"bold": l.Bold, "italic": l.Italic, "underline": l.Underline, "reverse": l.Reverse, "dim": l.Faint} {
		if on {
			group[key] = true
		}
	}
	return group
}
