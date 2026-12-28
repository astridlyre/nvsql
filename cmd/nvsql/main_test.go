package main

import (
	"bytes"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{name: "version", args: []string{"--version"}, want: "nvsql dev\n"},
		{name: "unknown flag", args: []string{"--nope"}, want: "Usage: nvsql [options]\n", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(tt.args, &out)
			if (err != nil) != tt.wantErr {
				t.Fatalf("run() error = %v, wantErr %v", err, tt.wantErr)
			}
			if out.String() != tt.want {
				t.Fatalf("run() output = %q, want %q", out.String(), tt.want)
			}
		})
	}
}
