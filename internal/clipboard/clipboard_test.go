package clipboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	wayland, x11 := map[string]string{"WAYLAND_DISPLAY": "wayland-1", "DISPLAY": ":0"}, map[string]string{"DISPLAY": ":0"}
	for _, tt := range []struct {
		name      string
		env       map[string]string
		installed []string
		want      string
	}{
		{"wayland", wayland, []string{"xclip", "wl-copy"}, "wl-copy"},
		{"wayland with only an X tool", wayland, []string{"xclip"}, "xclip"},
		{"x11", x11, []string{"wl-copy", "xsel"}, "xsel"},
		{"mac", nil, []string{"pbcopy"}, "pbcopy"},
		{"over ssh", nil, []string{"wl-copy", "xclip", "xsel"}, ""},
		{"nothing installed", wayland, nil, ""},
	} {
		got := Find(func(name string) string { return tt.env[name] }, func(name string) (string, error) {
			if slices.Contains(tt.installed, name) {
				return "/bin/" + name, nil
			}
			return "", errors.New("not found")
		})
		if len(got) == 0 && tt.want != "" || len(got) > 0 && got[0] != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// Like wl-copy, the tool leaves a process behind that keeps the text, and that
// must not keep us waiting.
func TestCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copied")
	tool := Clipboard{"sh", "-c", `cat > "$0"; sleep 5 &`, path}
	for _, text := range []string{"", "a\nb\n", "日本 \x1b[2J \x00", strings.Repeat("x", 5<<20)} {
		begin := time.Now()
		if err := tool.Copy(t.Context(), text); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(begin); took > 2*time.Second {
			t.Errorf("took %v", took)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != text {
			t.Errorf("copied %d bytes of %d, %v", len(got), len(text), err)
		}
	}
}

func TestCopyProblems(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	for name, tool := range map[string]Clipboard{
		"fails": {"sh", "-c", "cat >/dev/null; exit 3"}, "hangs": {"sleep", "9"}, "reads nothing": {"false"}, "is gone": {"/no/such/tool"},
	} {
		begin := time.Now()
		err := tool.Copy(ctx, strings.Repeat("secret", 100_000))
		if err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), tool[0]) {
			t.Errorf("a tool that %s: %v", name, err)
		}
		if took := time.Since(begin); took > 2*time.Second {
			t.Errorf("a tool that %s: took %v", name, took)
		}
	}
}
