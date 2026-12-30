package tui

import (
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// A setup command is done when the port answers. A socket has none.
func TestAddress(t *testing.T) {
	description := db.Description{Host: "host", Port: "port"}
	for host, want := range map[string]string{"127.0.0.1": "127.0.0.1:5432", "::1": "[::1]:5432", "/run/postgresql": ""} {
		if got := address(description, map[string]string{"host": host, "port": "5432"}); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
	if got := address(db.Description{}, nil); got != "" {
		t.Errorf("a file is at %q", got)
	}
}
