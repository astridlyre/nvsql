package cli

import (
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    Command
		wantErr string
	}{
		{name: "no arguments start the TUI", want: StartTUI{}},
		{name: "version", args: []string{"--version"}, want: ShowVersion{}},
		{name: "long help", args: []string{"--help"}, want: ShowUsage{}},
		{name: "short help", args: []string{"-h"}, want: ShowUsage{}},
		{name: "help wins over version", args: []string{"--version", "--help"}, want: ShowUsage{}},
		{name: "a flag set to false does nothing", args: []string{"--version=false"}, want: StartTUI{}},
		{name: "manual", args: []string{"--man"}, want: ShowManual{}},
		{name: "example config", args: []string{"--example-config"}, want: ShowExampleConfig{}},
		{name: "example keys", args: []string{"--example-keys"}, want: ShowExampleKeys{}},
		{name: "example theme", args: []string{"--example-theme"}, want: ShowExampleTheme{}},
		{name: "unknown flag", args: []string{"--nope"}, wantErr: "-nope"},
		{name: "unknown command", args: []string{"stray"}, wantErr: `"stray"`},

		{name: "store a password", args: []string{"password", "set", "work db"}, want: SetPassword{Connection: "work db"}},
		{name: "delete a password", args: []string{"password", "delete", "work"}, want: DeletePassword{Connection: "work"}},
		{name: "half a command", args: []string{"password"}, wantErr: `"password"`},
		{name: "connection missing", args: []string{"password", "set"}, wantErr: "<connection>"},
		{name: "connection empty", args: []string{"password", "set", ""}, wantErr: "<connection>"},
		// People will try this. The password would end up in the shell history.
		{name: "password as an argument", args: []string{"password", "set", "work", "hunter2"}, wantErr: "too many"},
		{name: "a script", args: []string{"completion", "zsh"}, want: PrintScript{Text: zsh}},
		{name: "shell missing", args: []string{"completion"}, wantErr: "<shell>"},
		{name: "another shell", args: []string{"completion", "tcsh"}, wantErr: "bash, fish or zsh"},
		{name: "two shells", args: []string{"completion", "zsh", "bash"}, wantErr: "too many"},
		{name: "a script asks", args: []string{"__complete", "password", "--help", ""}, want: Suggest{Words: []string{"password", "--help", ""}}},
		{name: "a script asks without a word", args: []string{"__complete"}, want: Suggest{Words: []string{}}},
		{name: "help beats a command", args: []string{"--help", "password", "set", "work"}, want: ShowUsage{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to mention %s", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("command = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestErrorsDoNotRepeatPasswords(t *testing.T) {
	if _, err := Parse([]string{"password", "set", "work", "hunter2"}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error = %v", err)
	}
}

func TestUsageListsEveryCommand(t *testing.T) {
	for _, want := range []string{"password set <connection>", "password delete <connection>", "completion <shell>"} {
		if !strings.Contains(Usage(), want) {
			t.Errorf("usage does not mention %q", want)
		}
	}
}

func TestUsageListsEveryOption(t *testing.T) {
	usage := Usage()
	for _, opt := range options {
		for _, name := range opt.names {
			if !strings.Contains(usage, dashed(name)) {
				t.Errorf("usage does not mention %s:\n%s", dashed(name), usage)
			}
		}
	}
}
