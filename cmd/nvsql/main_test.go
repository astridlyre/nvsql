package main

import (
	"bytes"
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/keyring"
	"flat9.dev/nvsql/internal/theme"
)

const goodConfig = `
	[editor]
	config = "~/init.lua"
	[[connections]]
	name = "work"
	adapter = "mysql"
	user = "me"
`

// fakeWorld records what run does to the outside world.
type fakeWorld struct {
	out       bytes.Buffer
	started   *app.State
	editor    []string
	passwords map[string]string
}

func (f *fakeWorld) Set(name string, password db.Secret) error {
	f.passwords[name] = password.Reveal()
	return nil
}

func (f *fakeWorld) Delete(name string) error {
	if _, ok := f.passwords[name]; !ok {
		return keyring.ErrMissing
	}
	delete(f.passwords, name)
	return nil
}

// runWith runs nvsql with a config file and answer to a password prompt.
func runWith(args []string, configFile *string, typed string) (*fakeWorld, error) {
	f := &fakeWorld{passwords: map[string]string{"old": "x"}}
	err := run(args, world{
		getenv: func(key string) string { return map[string]string{"HOME": "/home/me"}[key] },
		readFile: func(path string) ([]byte, error) {
			if configFile == nil || path != "/home/me/.config/nvsql/config.toml" {
				return nil, fs.ErrNotExist
			}
			return []byte(*configFile), nil
		},
		out:         &f.out,
		passwords:   f,
		askPassword: func(string) (db.Secret, error) { return db.NewSecret(typed), nil },
		isDark:      func() bool { return true },
		startTUI: func(state app.State, editor []string) error {
			f.started, f.editor = &state, editor
			return nil
		},
	})
	return f, err
}

func TestInformationNeedsNoConfig(t *testing.T) {
	broken := "[[["
	for arg, want := range map[string]string{"--version": "nvsql dev\n", "--help": cli.Usage() + "\n", "--example-config": config.Example} {
		f, err := runWith([]string{arg}, &broken, "")
		if err != nil || f.out.String() != want || f.started != nil {
			t.Errorf("%s: error %v, output %q", arg, err, f.out.String())
		}
	}
}

func TestManual(t *testing.T) {
	f, err := runWith([]string{"--man"}, nil, "")
	if err != nil || f.started != nil {
		t.Fatalf("error %v, started %v", err, f.started)
	}
	for _, want := range []string{"nvsql dev", "/.config/nvsql/config.toml", "/.local/share/nvsql/queries", "/.local/share/nvsql/saved", "/.local/state/nvsql/history", "/.local/state/nvsql/nvsql.log"} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("%s is missing", want)
		}
	}
}

// People redirect it into a file, so it has to work as it is.
func TestExampleTheme(t *testing.T) {
	f, err := runWith([]string{"--example-theme"}, nil, "")
	if err != nil || f.started != nil {
		t.Fatalf("error %v, started %v", err, f.started)
	}
	got, err := theme.Parse(f.out.Bytes())
	if want, _ := theme.BuiltIn("dark"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("not the dark theme: %v", err)
	}
	if !strings.Contains(f.out.String(), `theme = "theme.toml"`) {
		t.Error("does not say how to use it")
	}
}

func TestUnknownFlagShowsUsage(t *testing.T) {
	f, err := runWith([]string{"--nope"}, nil, "")
	if err == nil || f.out.String() != cli.Usage()+"\n" {
		t.Errorf("error %v, output %q", err, f.out.String())
	}
}

func TestStartsWithTheConfig(t *testing.T) {
	file := goodConfig
	f, err := runWith(nil, &file, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.started.Profiles) != 1 || f.started.Profiles[0].Fields["port"] != "3306" {
		t.Errorf("profiles = %+v", f.started.Profiles)
	}
	if want := "/home/me/.local/share/nvsql/queries"; f.started.QueryDir != want {
		t.Errorf("queries in %q, want %q", f.started.QueryDir, want)
	}
	if want := "/home/me/.local/share/nvsql/saved"; f.started.SavedDir != want {
		t.Errorf("saved queries in %q, want %q", f.started.SavedDir, want)
	}
	if want := "/home/me/.local/state/nvsql/history"; f.started.HistoryDir != want {
		t.Errorf("history in %q, want %q", f.started.HistoryDir, want)
	}
	if want := []string{"nvim", "--embed", "-u", "/home/me/init.lua"}; !reflect.DeepEqual(f.editor, want) {
		t.Errorf("editor = %q, want %q", f.editor, want)
	}
}

// The theme's path is relative to the config file.
func TestTheme(t *testing.T) {
	run := func(line, file, text string) (*fakeWorld, error) {
		f := &fakeWorld{}
		return f, run(nil, world{
			getenv: func(key string) string { return map[string]string{"HOME": "/home/me"}[key] },
			readFile: func(path string) ([]byte, error) {
				switch path {
				case "/home/me/.config/nvsql/config.toml":
					return []byte(line), nil
				case file:
					return []byte(text), nil
				}
				return nil, fs.ErrNotExist
			},
			startTUI: func(state app.State, editor []string) error {
				f.started = &state
				return nil
			},
		})
	}
	for line, file := range map[string]string{
		`theme = "dark.toml"`: "/home/me/.config/nvsql/dark.toml", `theme = "~/t.toml"`: "/home/me/t.toml", `theme = "/etc/t.toml"`: "/etc/t.toml",
	} {
		f, err := run(line, file, "accent = 9")
		if err != nil || f.started.Theme.Look(theme.Accent).Foreground.Value != 9 {
			t.Errorf("%s: %v", line, err)
		}
	}
	// A typo shouldn't silently give the default colours.
	if _, err := run(`theme = "gone.toml"`, "", ""); err == nil || !strings.Contains(err.Error(), "gone.toml") {
		t.Errorf("missing file: %v", err)
	}
	if _, err := run(`theme = "x.toml"`, "/home/me/.config/nvsql/x.toml", "acent = 1"); err == nil || !strings.Contains(err.Error(), "x.toml") || !strings.Contains(err.Error(), "acent") {
		t.Errorf("broken file: %v", err)
	}
}

// Without a choice the theme follows the background of the terminal.
func TestBuiltInThemes(t *testing.T) {
	for _, tt := range []struct {
		line       string
		dark       bool
		background uint32
		asks       bool
	}{
		{``, true, 0x1a1918, true}, {``, false, 0xfaf2eb, true}, {`theme = "auto"`, false, 0xfaf2eb, true},
		{`theme = "dark"`, false, 0x1a1918, false}, {`theme = "light"`, true, 0xfaf2eb, false}, {`theme = "terminal"`, true, 0, false},
	} {
		f, asked := &fakeWorld{}, false
		err := run(nil, world{
			getenv:   func(key string) string { return map[string]string{"HOME": "/home/me"}[key] },
			readFile: func(string) ([]byte, error) { return []byte(tt.line), nil },
			isDark:   func() bool { asked = true; return tt.dark },
			startTUI: func(state app.State, _ []string) error { f.started = &state; return nil },
		})
		if err != nil || f.started.Theme.Background.Value != tt.background || asked != tt.asks {
			t.Errorf("%s, dark %v: %v, background %06x, asked %v", tt.line, tt.dark, err, f.started.Theme.Background.Value, asked)
		}
	}
}

func TestStartsWithoutAConfig(t *testing.T) {
	f, err := runWith(nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.started.Profiles) != 0 || f.started.ConfigPath != "/home/me/.config/nvsql/config.toml" {
		t.Errorf("state = %+v", f.started)
	}
}

func TestBrokenConfigStopsTheStart(t *testing.T) {
	file := "[[connections]]\nname = \"work\"\nadapter = \"oracle\""
	f, err := runWith(nil, &file, "")
	if err == nil || !strings.Contains(err.Error(), "config.toml") || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("error = %v", err)
	}
	if f.started != nil {
		t.Error("started anyway")
	}
}

func TestPasswordCommands(t *testing.T) {
	file := goodConfig
	f, err := runWith([]string{"password", "set", "work"}, &file, "hunter2")
	if err != nil || f.passwords["work"] != "hunter2" {
		t.Errorf("set: %v, stored %q", err, f.passwords)
	}
	if strings.Contains(f.out.String(), "hunter2") || !strings.Contains(f.out.String(), "work") {
		t.Errorf("output %q", f.out.String())
	}

	// A typo would otherwise store a password nobody ever finds.
	if f, err := runWith([]string{"password", "set", "wrok"}, &file, "x"); err == nil || !strings.Contains(err.Error(), "work") || len(f.passwords) != 1 {
		t.Errorf("unknown connection: error %v, stored %q", err, f.passwords)
	}
	if f, err := runWith([]string{"password", "set", "work"}, &file, ""); err == nil || len(f.passwords) != 1 {
		t.Errorf("empty password: error %v, stored %q", err, f.passwords)
	}

	// Deleting must work for connections that have left the config.
	if f, err := runWith([]string{"password", "delete", "old"}, nil, ""); err != nil || len(f.passwords) != 0 {
		t.Errorf("delete: %v, left %q", err, f.passwords)
	}
	if _, err := runWith([]string{"password", "delete", "nope"}, nil, ""); !errors.Is(err, keyring.ErrMissing) {
		t.Errorf("delete unknown: %v", err)
	}
}

func TestSuggestsConnections(t *testing.T) {
	file, broken := goodConfig, "[[["
	for name, tt := range map[string]struct {
		file *string
		want string
	}{"a config": {&file, "work\tmysql\n"}, "none": {nil, ""}, "a broken one": {&broken, ""}} {
		f, err := runWith([]string{"__complete", "password", "set", ""}, tt.file, "")
		if err != nil || f.out.String() != tt.want {
			t.Errorf("%s: %v, %q", name, err, f.out.String())
		}
	}
}

func TestExampleConfigIsValid(t *testing.T) {
	file := config.Example
	f, err := runWith(nil, &file, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, adapter := range adapters { // it shows how to use each of them
		name := adapter.Describe().Name
		if !slices.ContainsFunc(f.started.Profiles, func(p config.Profile) bool { return p.Adapter == name }) {
			t.Errorf("no example for %s", name)
		}
	}
}

// The whole way, from the example to the app: what it prints can be put to use.
func TestExampleKeys(t *testing.T) {
	broken := "[[["
	f, err := runWith([]string{"--example-keys"}, &broken, "")
	if err != nil || f.started != nil {
		t.Fatalf("error %v, started %v", err, f.started)
	}
	file := strings.Replace(f.out.String(), `# "disconnect" = "X"`, `"disconnect" = "ctrl+x"`, 1)
	f, err = runWith(nil, &file, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := keymap.First(app.Bindings(*f.started), keymap.Disconnect); got != "ctrl+x" {
		t.Errorf("disconnect is on %q", got)
	}
	file = "[keys]\ndisconnect = \"j\"\n"
	if f, err := runWith(nil, &file, ""); err == nil || f.started != nil || !strings.Contains(err.Error(), `can't both be "j"`) {
		t.Errorf("started with clashing keys: %v", err)
	}
}

func TestPromptForMutations(t *testing.T) {
	bold := "prompt_for_mutations = false\n" + goodConfig
	good := goodConfig
	for name, tt := range map[string]struct {
		file *string
		want bool
	}{"no file": {nil, true}, "nothing said": {&good, true}, "turned off": {&bold, false}} {
		f, err := runWith(nil, tt.file, "")
		if err != nil || f.started.PromptForMutations != tt.want {
			t.Errorf("%s: %v, %v", name, f.started, err)
		}
	}
}
