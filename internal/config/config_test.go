package config

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
)

// Two made-up databases that differ as much as real ones do.
var adapters = []db.Description{
	{Name: "server", Password: true, Fields: []db.Field{
		{Name: "host", Default: "127.0.0.1"},
		{Name: "port", Default: "1234", Number: true},
		{Name: "user", Required: true},
		{Name: "tls", Default: "off", Choices: []string{"on", "off"}},
	}},
	{Name: "file", Fields: []db.Field{{Name: "path", Required: true}}},
}

func TestParse(t *testing.T) {
	got, err := Parse([]byte(`
		[editor]
		config = "~/init.lua"

		[[connections]]
		name = "work db"
		adapter = "server"
		user = "me"
		port = 3307

		[[connections]]
		name = "local"
		adapter = "file"
		path = "/tmp/x.db"
	`), adapters)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Keymap: keymap.Default,
		PromptForMutations: true,
		Editor:             Editor{Config: "~/init.lua"},
		Profiles: []Profile{
			{Name: "work db", Adapter: "server", Password: true, Fields: map[string]string{"host": "127.0.0.1", "port": "3307", "user": "me", "tls": "off"}, CountRows: true, History: true},
			{Name: "local", Adapter: "file", Fields: map[string]string{"path": "/tmp/x.db"}, CountRows: true, History: true},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

func TestPromptForMutations(t *testing.T) {
	for text, want := range map[string]bool{"": true, "prompt_for_mutations = true": true, "prompt_for_mutations = false": false} {
		if got, err := Parse([]byte(text), adapters); err != nil || got.PromptForMutations != want {
			t.Errorf("%q: %v, %v", text, got.PromptForMutations, err)
		}
	}
	for _, text := range []string{`prompt_for_mutations = "no"`, "prompt_for_mutations = 0"} {
		if _, err := Parse([]byte(text), adapters); err == nil || !strings.Contains(err.Error(), "prompt_for_mutations must be true or false") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// A connection follows the top of the file unless it says otherwise.
func TestSwitchesOfAConnection(t *testing.T) {
	const connection = "[[connections]]\nname = \"work\"\nadapter = \"file\"\npath = \"x\"\n"
	for key, read := range map[string]func(Profile) bool{
		"count_rows": func(p Profile) bool { return p.CountRows },
		"history":    func(p Profile) bool { return p.History },
	} {
		on, off := key+" = true\n", key+" = false\n"
		for text, want := range map[string]bool{
			connection: true, connection + off: false, off + connection: false, off + connection + on: true, on + connection + off: false,
		} {
			if got, err := Parse([]byte(text), adapters); err != nil || read(got.Profiles[0]) != want {
				t.Errorf("%q: %+v, %v", text, got.Profiles, err)
			}
		}
		for text, want := range map[string]string{
			key + ` = "no"`: key + " must be true or false", connection + key + " = 0": `"work": ` + key + " must be true or false",
		} {
			if _, err := Parse([]byte(text), adapters); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v", text, err)
			}
		}
	}
}

// Whoever names an authority believes that it counts.
func TestSettingsThatNeedOthers(t *testing.T) {
	const connection = "[[connections]]\nname = \"work\"\nadapter = \"server\"\n"
	adapters := []db.Description{{Name: "server", Fields: []db.Field{
		{Name: "tls", Default: "off", Choices: []string{"on", "off"}},
		{Name: "ca", Needs: [2]string{"tls", "on"}},
	}}}
	for text, want := range map[string]string{
		"ca = \"x\"":                `ca means nothing without tls = "on"`,
		"ca = \"x\"\ntls = \"off\"": `ca means nothing without tls = "on"`,
		"ca = \"x\"\ntls = \"on\"":  "",
		"tls = \"on\"":              "",
	} {
		if _, err := Parse([]byte(connection+text), adapters); (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestSetup(t *testing.T) {
	const connection = "[[connections]]\nname = \"work\"\nadapter = \"file\"\npath = \"x\"\n"
	for text, want := range map[string]Setup{
		connection:                        {},
		connection + `setup = "ssh -N x"`: {"ssh -N x", 30 * time.Second},
		connection + "setup = \"ssh -N x\"\nsetup_timeout = 120": {"ssh -N x", 2 * time.Minute},
	} {
		if got, err := Parse([]byte(text), adapters); err != nil || got.Profiles[0].Setup != want {
			t.Errorf("%q: %+v, %v", text, got.Profiles, err)
		}
	}
	for text, want := range map[string]string{
		`setup = ["ssh", "x"]`:                    "setup must be",
		"setup = \"x\"\nsetup_timeout = 0":        "setup_timeout must be",
		"setup = \"x\"\nsetup_timeout = \"long\"": "setup_timeout must be",
		"setup_timeout = 5":                       "setup_timeout needs a setup",
		"auto_reconnect = 1":                      "auto_reconnect must be true or false",
	} {
		if _, err := Parse([]byte(connection+text), adapters); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestAutoReconnect(t *testing.T) {
	const connection = "[[connections]]\nname = \"work\"\nadapter = \"file\"\npath = \"x\"\n"
	for text, want := range map[string]bool{
		connection: false, connection + "auto_reconnect = true": true, "auto_reconnect = true\n" + connection: true,
		"auto_reconnect = true\n" + connection + "auto_reconnect = false": false,
	} {
		if got, err := Parse([]byte(text), adapters); err != nil || got.Profiles[0].AutoReconnect != want {
			t.Errorf("%q: %+v, %v", text, got.Profiles, err)
		}
	}
}

func TestParseEmpty(t *testing.T) {
	if got, err := Parse(nil, adapters); err != nil || len(got.Profiles) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// Each message has to name the connection and what is wrong with it.
func TestParseRejects(t *testing.T) {
	connection := func(lines string) string { return "[[connections]]\nname = \"work\"\n" + lines }
	tests := []struct {
		name, text string
		want       []string
	}{
		{"broken TOML", "[[connections", []string{"line 1"}},
		{"unknown setting", "colour = 1", []string{"colour"}},
		{"unknown editor setting", "[editor]\nconfg = \"x\"", []string{"editor", "confg"}},
		{"a number too big", "history = false\nx = 99999999999999999999", []string{"line 2"}},
		{"no name", "[[connections]]\nadapter = \"file\"\npath = \"x\"", []string{"connection 1", "name"}},
		{"name used twice", connection("adapter = \"file\"\npath = \"x\"\n") + connection("adapter = \"file\"\npath = \"y\""), []string{"work", "twice"}},
		{"names that share a file on a Mac", connection("adapter = \"file\"\npath = \"x\"\n") + strings.Replace(connection("adapter = \"file\"\npath = \"y\""), "work", "WORK", 1), []string{`"WORK"`, `"work"`, "capitals"}},
		{"no adapter", connection(""), []string{"work", "adapter", "server", "file"}},
		{"unknown adapter", connection(`adapter = "oracle"`), []string{"work", "oracle", "server", "file"}},
		{"unknown field", connection("adapter = \"file\"\npath = \"x\"\nhost = \"y\""), []string{"work", "host"}},
		{"required field missing", connection(`adapter = "server"`), []string{"work", "user"}},
		{"required field empty", connection("adapter = \"server\"\nuser = \"\""), []string{"work", "user"}},
		{"not a number", connection("adapter = \"server\"\nuser = \"x\"\nport = \"abc\""), []string{"work", "port", "number"}},
		{"not a choice", connection("adapter = \"server\"\nuser = \"x\"\ntls = \"maybe\""), []string{"work", "tls", "maybe", "on", "off"}},
		{"not text", connection("adapter = \"server\"\nuser = [1]"), []string{"work", "user"}},
		{"several at once", connection("adapter = \"server\"\nport = \"abc\""), []string{"port", "user"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.text), adapters)
			if err == nil {
				t.Fatal("no error")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestParseRefusesPasswords(t *testing.T) {
	_, err := Parse([]byte("[[connections]]\nname = \"work\"\nadapter = \"server\"\nuser = \"x\"\npassword = \"hunter2\""), adapters)
	if err == nil || !strings.Contains(err.Error(), `nvsql password set "work"`) {
		t.Errorf("error = %v, want it to say how to store the password", err)
	}
	if err != nil && strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error repeats the password: %v", err)
	}
	// A syntax error next to a password must not quote it either.
	_, err = Parse([]byte("password = \"hunter2\" oops"), adapters)
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error = %v", err)
	}
}

func TestPath(t *testing.T) {
	tests := []struct {
		env     map[string]string
		want    string
		wantErr bool
	}{
		{env: map[string]string{"XDG_CONFIG_HOME": "/cfg", "HOME": "/home/me"}, want: "/cfg/nvsql/config.toml"},
		{env: map[string]string{"XDG_CONFIG_HOME": "relative", "HOME": "/home/me"}, want: "/home/me/.config/nvsql/config.toml"},
		{wantErr: true},
	}
	for _, tt := range tests {
		got, err := Path(func(key string) string { return tt.env[key] })
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("%v: got %q, %v", tt.env, got, err)
		}
	}
}

func TestEditorCommand(t *testing.T) {
	tests := map[string][]string{
		"":            {"nvim", "--embed", "--clean", "-c", "lua require('nvsql.config')"},
		"/x/init.lua": {"nvim", "--embed", "-u", "/x/init.lua"},
		"~/init.lua":  {"nvim", "--embed", "-u", "/home/me/init.lua"},
		"~other/x":    {"nvim", "--embed", "-u", "~other/x"},
	}
	for file, want := range tests {
		if got := (Editor{Config: file}).Command("/home/me"); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", file, got, want)
		}
	}
}

func TestQueryDir(t *testing.T) {
	for _, tt := range []struct{ data, home, want string }{
		{"/data", "/home/me", "/data/nvsql/queries"}, {"", "/home/me", "/home/me/.local/share/nvsql/queries"}, {"relative", "/home/me", "/home/me/.local/share/nvsql/queries"}, {"", "", ""},
	} {
		got, err := QueryDir(func(key string) string { return map[string]string{"XDG_DATA_HOME": tt.data, "HOME": tt.home}[key] })
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("%+v: %q, %v", tt, got, err)
		}
	}
}

func TestHistoryDir(t *testing.T) {
	for _, tt := range []struct{ state, home, want string }{
		{"/state", "/home/me", "/state/nvsql/history"}, {"relative", "/home/me", "/home/me/.local/state/nvsql/history"}, {"", "", ""},
	} {
		got, err := HistoryDir(func(key string) string { return map[string]string{"XDG_STATE_HOME": tt.state, "HOME": tt.home}[key] })
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("%+v: %q, %v", tt, got, err)
		}
	}
}
