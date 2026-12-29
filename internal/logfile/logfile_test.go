package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPath(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{name: "state dir set", env: map[string]string{"XDG_STATE_HOME": "/state", "HOME": "/home/me"}, want: "/state/nvsql/nvsql.log"},
		{name: "falls back to home", env: map[string]string{"HOME": "/home/me"}, want: "/home/me/.local/state/nvsql/nvsql.log"},
		{name: "relative state dir is ignored, as the XDG spec requires", env: map[string]string{"XDG_STATE_HOME": "state", "HOME": "/home/me"}, want: "/home/me/.local/state/nvsql/nvsql.log"},
		{name: "nowhere to go", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Path(func(key string) string { return tt.env[key] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Path() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOpenAppendsAndStaysPrivate(t *testing.T) {
	// A strict umask would hide permissions that are too open.
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	path := filepath.Join(t.TempDir(), "new", "dir", "nvsql.log")
	for _, message := range []string{"first run", "second run"} {
		logger, closer, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		logger.Info(message, "answer", 42)
		if err := closer.Close(); err != nil {
			t.Fatal(err)
		}
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first run", "second run", "answer=42"} {
		if !strings.Contains(string(content), want) {
			t.Errorf("log lacks %q:\n%s", want, content)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("permissions = %o, want 600", got)
	}
}

func TestOpenReportsFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(filepath.Join(file, "nvsql.log")); err == nil {
		t.Error("no error for a path below a regular file")
	}
}
