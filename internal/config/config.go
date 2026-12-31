// Package config reads nvsql's config file. It is pure: the shell does the
// reading, this package makes sense of the contents.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/sqltext"
)

// Example is a config file that shows every setting.
//
//go:embed example.toml
var Example string

// Config is the whole config file.
type Config struct {
	Theme  string // a built-in theme or a file, as written; empty means nvsql chooses
	Editor Editor
	// PromptForMutations asks before running what may change something. It is
	// true unless the file says otherwise.
	PromptForMutations bool
	Profiles           []Profile // in the order of the file
	Keymap             []keymap.Binding
}

// Editor configures the embedded Neovim.
type Editor struct {
	Config string // a Neovim config file; empty means none
}

// Profile is a saved connection.
type Profile struct {
	Name     string
	Adapter  string
	Fields   map[string]string // a value for every field the adapter has
	Password bool              // whether connecting takes a password
	Syntax   sqltext.Syntax    // how the adapter writes SQL
	// CountRows finds out how many rows there are if a result was cut off.
	CountRows bool
	// History keeps what ran in a file.
	History bool
	// AutoReconnect connects again as soon as the connection is lost, instead of
	// at the next query.
	AutoReconnect bool
	Setup         Setup
}

// Setup is a command that makes the database reachable.
type Setup struct {
	Command string        // a line for the shell; empty means none
	Timeout time.Duration // how long it may take until the database answers
}

// setupTimeout is enough for most tunnels. Logging in by hand takes longer.
const setupTimeout = 30 * time.Second

// Path returns where the config file lives, following the XDG rules.
func Path(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "nvsql", "config.toml"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".config", "nvsql", "config.toml"), nil
	}
	return "", errors.New("find config file: neither XDG_CONFIG_HOME nor HOME is set")
}

// QueryDir returns where the queries of each connection are kept, following the
// XDG rules.
func QueryDir(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "nvsql", "queries"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "share", "nvsql", "queries"), nil
	}
	return "", errors.New("find queries: neither XDG_DATA_HOME nor HOME is set")
}

// SavedDir returns where saved queries are kept, next to the others.
func SavedDir(getenv func(string) string) (string, error) {
	queries, err := QueryDir(getenv)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(queries), "saved"), nil
}

// HistoryDir returns where the history of each connection is kept, following the
// XDG rules.
func HistoryDir(getenv func(string) string) (string, error) {
	if dir := getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "nvsql", "history"), nil
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "state", "nvsql", "history"), nil
	}
	return "", errors.New("find history: neither XDG_STATE_HOME nor HOME is set")
}

// ThemePath returns where the theme file is. A relative path starts from the
// folder of the config file.
func (c Config) ThemePath(configPath, home string) string {
	if rest, ok := strings.CutPrefix(c.Theme, "~/"); ok {
		return filepath.Join(home, rest)
	}
	if filepath.IsAbs(c.Theme) {
		return c.Theme
	}
	return filepath.Join(filepath.Dir(configPath), c.Theme)
}

// Command returns the command that starts Neovim for nvsql.
func (e Editor) Command(home string) []string {
	if e.Config == "" {
		return []string{"nvim", "--embed", "--clean", "-c", "lua require('nvsql.config')"}
	}
	file := e.Config
	if rest, ok := strings.CutPrefix(file, "~/"); ok {
		file = filepath.Join(home, rest)
	}
	return []string{"nvim", "--embed", "-u", file}
}

// Parse reads a config file and checks its connections against the adapters.
// It reports every problem it finds, not just the first.
func Parse(text []byte, adapters []db.Description) (Config, error) {
	var file struct {
		Theme       any              `toml:"theme"`
		Editor      map[string]any   `toml:"editor"`
		Connections []map[string]any `toml:"connections"`
	}
	if err := toml.Unmarshal(text, &file); err != nil {
		return Config{}, syntaxError(err)
	}
	var top map[string]any
	if err := toml.Unmarshal(text, &top); err != nil { // this one looks at all of it
		return Config{}, syntaxError(err)
	}

	errs := unknownKeys("", top, "theme", "prompt_for_mutations", "count_rows", "history", "auto_reconnect", "editor", "keys", "connections")
	bindings, problems := parseKeys(top["keys"])
	errs = append(errs, problems...)
	errs = append(errs, unknownKeys("editor: ", file.Editor, "config")...)
	editor, err := toText(file.Editor["config"])
	if err != nil {
		errs = append(errs, fmt.Errorf("editor: config %w", err))
	}

	theme, err := toText(file.Theme)
	if err != nil {
		errs = append(errs, fmt.Errorf("theme %w", err))
	}

	prompt, err := toBool(top, "prompt_for_mutations", true)
	if err != nil {
		errs = append(errs, err)
	}
	var defaults Profile // for what a connection doesn't say itself
	if defaults.CountRows, err = toBool(top, "count_rows", true); err != nil {
		errs = append(errs, err)
	}

	if defaults.History, err = toBool(top, "history", true); err != nil {
		errs = append(errs, err)
	}
	if defaults.AutoReconnect, err = toBool(top, "auto_reconnect", false); err != nil {
		errs = append(errs, err)
	}

	config := Config{Theme: theme, Keymap: bindings, PromptForMutations: prompt, Editor: Editor{Config: editor}}
	seen := map[string]string{} // the names, by how a Mac sees them
	for i, settings := range file.Connections {
		profile, problems := parseProfile(settings, defaults, adapters)
		label := fmt.Sprintf("connection %q", profile.Name)
		if profile.Name == "" {
			label = fmt.Sprintf("connection %d", i+1)
		}
		if other, found := seen[strings.ToLower(profile.Name)]; found && other == profile.Name {
			problems = append(problems, errors.New("the name is used twice"))
		} else if found { // each has files of its own, and some systems would take them for the same
			problems = append(problems, fmt.Errorf("the name differs from %q only in capitals", other))
		}
		if profile.Name != "" {
			seen[strings.ToLower(profile.Name)] = profile.Name
		}
		for _, problem := range problems {
			errs = append(errs, fmt.Errorf("%s: %w", label, problem))
		}
		config.Profiles = append(config.Profiles, profile)
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return config, nil
}

// parseKeys reads the keys of actions: one, or a list of them.
func parseKeys(setting any) ([]keymap.Binding, []error) {
	settings, isTable := setting.(map[string]any)
	if setting != nil && !isTable {
		return nil, []error{errors.New(`keys must be a table: a line with [keys], and lines like "copy value" = "y c" below it`)}
	}
	var errs []error
	wanted := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		keys, ok := toTexts(settings[name])
		if !ok {
			errs = append(errs, fmt.Errorf("keys: %q must be a key in quotes, or a list of them", name))
			continue
		}
		wanted[name] = keys
	}
	bindings, problems := keymap.Change(keymap.Default, wanted)
	for _, problem := range problems {
		errs = append(errs, fmt.Errorf("keys: %w", problem))
	}
	return bindings, errs
}

// toTexts reads a text or a list of them.
func toTexts(value any) ([]string, bool) {
	items, isList := value.([]any)
	if !isList {
		items = []any{value}
	}
	texts := make([]string, len(items))
	for i, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		texts[i] = text
	}
	return texts, true
}

// syntaxError says where the problem is. It leaves out the text of the line,
// which could hold a password someone put there by mistake.
func syntaxError(err error) error {
	var decode *toml.DecodeError
	if errors.As(err, &decode) {
		line, column := decode.Position()
		return fmt.Errorf("line %d, column %d: %s", line, column, decode.Error())
	}
	return errors.New("not a valid TOML file")
}

func parseProfile(settings map[string]any, defaults Profile, adapters []db.Description) (Profile, []error) {
	var errs []error
	text := func(key string) string {
		value, err := toText(settings[key])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %w", key, err))
		}
		return value
	}

	profile := Profile{Name: text("name"), Adapter: text("adapter")}
	var err error
	if profile.CountRows, err = toBool(settings, "count_rows", defaults.CountRows); err != nil {
		errs = append(errs, err)
	}
	if profile.History, err = toBool(settings, "history", defaults.History); err != nil {
		errs = append(errs, err)
	}
	if profile.AutoReconnect, err = toBool(settings, "auto_reconnect", defaults.AutoReconnect); err != nil {
		errs = append(errs, err)
	}
	if profile.Setup, err = parseSetup(settings); err != nil {
		errs = append(errs, err)
	}
	if profile.Name == "" {
		errs = append(errs, errors.New("name is missing"))
	}
	if _, found := settings["password"]; found {
		errs = append(errs, fmt.Errorf("passwords don't belong in this file; remove it and run: nvsql password set %q", profile.Name))
	}

	i := slices.IndexFunc(adapters, func(d db.Description) bool { return d.Name == profile.Adapter })
	if i < 0 {
		names := make([]string, len(adapters))
		for i, d := range adapters {
			names[i] = d.Name
		}
		problem := fmt.Errorf("unknown adapter %q, want one of: %s", profile.Adapter, strings.Join(names, ", "))
		return profile, append(errs, problem)
	}
	adapter := adapters[i]
	profile.Password, profile.Syntax = adapter.Password, adapter.Syntax

	known := []string{"name", "adapter", "password", "count_rows", "history", "auto_reconnect", "setup", "setup_timeout"}
	profile.Fields = make(map[string]string, len(adapter.Fields))
	for _, field := range adapter.Fields {
		known = append(known, field.Name)
		value := text(field.Name)
		if value == "" {
			value = field.Default
		}
		if err := check(field, value); err != nil {
			errs = append(errs, fmt.Errorf("%s %w", field.Name, err))
		}
		profile.Fields[field.Name] = value
		if need := field.Needs; value != "" && need[0] != "" && profile.Fields[need[0]] != need[1] {
			errs = append(errs, fmt.Errorf("%s means nothing without %s = %q", field.Name, need[0], need[1]))
		}
	}
	return profile, append(errs, unknownKeys("", settings, known...)...)
}

func parseSetup(settings map[string]any) (Setup, error) {
	command, isText := settings["setup"].(string)
	if settings["setup"] != nil && !isText {
		return Setup{}, errors.New("setup must be a command line in quotes")
	}
	timeout := setupTimeout
	if value, found := settings["setup_timeout"]; found {
		seconds, ok := value.(int64)
		if !ok || seconds < 1 || seconds > 3600 {
			return Setup{}, errors.New("setup_timeout must be a number of seconds, from 1 to 3600")
		}
		if command == "" {
			return Setup{}, errors.New("setup_timeout needs a setup")
		}
		timeout = time.Duration(seconds) * time.Second
	}
	if command == "" {
		return Setup{}, nil
	}
	return Setup{Command: command, Timeout: timeout}, nil
}

func check(field db.Field, value string) error {
	if value == "" {
		if field.Required {
			return errors.New("is missing")
		}
		return nil
	}
	if _, err := strconv.Atoi(value); field.Number && err != nil {
		return fmt.Errorf("must be a number, not %q", value)
	}
	if len(field.Choices) > 0 && !slices.Contains(field.Choices, value) {
		return fmt.Errorf("can't be %q, want one of: %s", value, strings.Join(field.Choices, ", "))
	}
	return nil
}

func unknownKeys(prefix string, settings map[string]any, known ...string) []error {
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		if !slices.Contains(known, key) {
			errs = append(errs, fmt.Errorf("%sunknown setting %q", prefix, key))
		}
	}
	return errs
}

// toBool reads a setting that is on or off.
func toBool(settings map[string]any, key string, otherwise bool) (bool, error) {
	value, found := settings[key]
	if !found {
		return otherwise, nil
	}
	on, ok := value.(bool)
	if !ok {
		return otherwise, fmt.Errorf("%s must be true or false", key)
	}
	return on, nil
}

// toText accepts the plain TOML values, so that port = 3306 and port = "3306"
// mean the same.
func toText(value any) (string, error) {
	switch value := value.(type) {
	case nil:
		return "", nil
	case string:
		return value, nil
	case int64, bool:
		return fmt.Sprint(value), nil
	}
	return "", errors.New("must be plain text or a number")
}
