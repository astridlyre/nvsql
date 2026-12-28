package main

import (
	"bytes"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/cli"
)

func TestRun(t *testing.T) {
	usage := cli.Usage() + "\n"

	tests := []struct {
		name    string
		args    []string
		want    string
		wantTUI bool
		wantErr bool
	}{
		{name: "version", args: []string{"--version"}, want: "nvsql dev\n"},
		{name: "help", args: []string{"--help"}, want: usage},
		{name: "unknown flag", args: []string{"--nope"}, want: usage, wantErr: true},
		{name: "no arguments", wantTUI: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			started := false
			startTUI := func(app.State) error {
				started = true
				return nil
			}

			err := run(tt.args, &out, startTUI)
			if (err != nil) != tt.wantErr {
				t.Fatalf("run() error = %v, wantErr %v", err, tt.wantErr)
			}
			if out.String() != tt.want {
				t.Errorf("run() output = %q, want %q", out.String(), tt.want)
			}
			if started != tt.wantTUI {
				t.Errorf("TUI started = %v, want %v", started, tt.wantTUI)
			}
		})
	}
}
