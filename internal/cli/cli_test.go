package cli

import (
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
		{name: "unknown flag", args: []string{"--nope"}, wantErr: "-nope"},
		{name: "stray argument", args: []string{"stray"}, wantErr: `"stray"`},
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
			if got != tt.want {
				t.Errorf("command = %#v, want %#v", got, tt.want)
			}
		})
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
