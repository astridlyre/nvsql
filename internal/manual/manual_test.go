package manual

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/keymap"
)

// files hold what the language of the page would take for something else.
var files = []File{
	{"~/.config/x.toml", "the config"}, {`~/a\fBb\n`, `a \(em b`}, {".hidden", ".SH not a heading"}, {"'quoted'", "'br not a command"}, {`say "a b"`, "a name with quotes"}, {"a-b--c", "^ ` ~ \" -"},
}

// struck is how a terminal without styles shows bold and underlined letters.
var struck = regexp.MustCompile(".\x08")

// read shows a page like the real man does, in lines so long that none wraps,
// and fails if man has anything to complain about.
func read(t *testing.T, page string) string {
	t.Helper()
	if _, err := exec.LookPath("man"); err != nil {
		if os.Getenv("NVSQL_REQUIRE_SHELLS") != "" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	command := exec.CommandContext(t.Context(), "man", "--warnings", "-E", "UTF-8", "-l", "-")
	command.Env = append(os.Environ(), "MANWIDTH=400", "LC_ALL=C.UTF-8", "MANPAGER=cat", "MANOPT=", "MANROFFOPT=")
	command.Stdin = strings.NewReader(page)
	var out, complaints bytes.Buffer
	command.Stdout, command.Stderr = &out, &complaints
	if err := command.Run(); err != nil || complaints.Len() > 0 {
		t.Fatalf("man: %v\n%s", err, complaints.String())
	}
	return struck.ReplaceAllString(out.String(), "")
}

func TestThePageTellsEverything(t *testing.T) {
	shown := read(t, Page("v1.2-beta", files))
	var want []string
	for _, entry := range append(cli.Commands(), cli.Options()...) {
		want = append(want, entry.Typed, entry.Help)
	}
	for _, section := range keymap.Guide(keymap.Default) {
		want = append(want, section.Title)
		for _, entry := range section.Entries {
			want = append(want, entry.Keys, entry.Help)
		}
	}
	for _, file := range files {
		want = append(want, file.Path, file.Help)
	}
	want = append(want, strings.Split(config.Example, "\n")...)
	want = append(want, "v1.2-beta", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "nvim(1)",
		"source <(nvsql completion bash)", "nvsql completion fish | source", website)
	for _, text := range want {
		if !strings.Contains(shown, text) {
			t.Errorf("%q is missing", text)
		}
	}
	// The usual headings, in the usual order.
	at := 0
	for _, heading := range []string{"NAME", "SYNOPSIS", "DESCRIPTION", "COMMANDS", "OPTIONS", "KEYS", "CONFIGURATION", "FILES", "ENVIRONMENT", "EXIT STATUS", "SEE ALSO"} {
		i := strings.Index(shown[at:], "\n"+heading+"\n")
		if i < 0 {
			t.Fatalf("no %s after the one before:\n%s", heading, shown)
		}
		at += i
	}
	if t.Failed() {
		t.Log(shown)
	}
}

// The line "nvsql - ..." is what apropos and whatis look for.
func TestThePageCanBeFound(t *testing.T) {
	if page := Page("dev", nil); !regexp.MustCompile(`\n\.SH NAME\nnvsql \\- [a-z][^\n]+\n\.SH `).MatchString(page) {
		t.Errorf("starts with %.200q", page)
	}
}

// Some systems show these signs as typographic ones, which nobody can paste into
// a shell. The real man here may not, so this looks at the page itself.
func TestSignsStayWhatTheyAre(t *testing.T) {
	page := Page("dev", files)
	for _, sign := range []string{"'", "`", "^", "~"} {
		if strings.Contains(page, sign) {
			t.Errorf("a bare %s", sign)
		}
	}
	if bare := regexp.MustCompile(`[^\\]-.*`).FindString(page); bare != "" {
		t.Errorf("a bare - in %q", bare)
	}
}
