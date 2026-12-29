package main

import (
	"bytes"
	"context"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/cli"
)

// names are connections that a careless script would tear apart, or run.
var names = []string{
	"work", "two words", "it's", `quo"te`, "$(touch pwned)", "`touch pwned`", "; touch pwned", "eu:prod", "eu:test", "k=v",
	"me@host", `back\slash`, "*", "~home", "#1", "ünï", "&bg", "%s", "!x", "a|b", "[ab]", "{c,d}", "<in", "-dash",
}

// TestMain lets the shells run this test program as nvsql. Building nvsql for them
// would take minutes where nothing is cached, and slow down all other tests.
func TestMain(m *testing.M) {
	if os.Getenv("NVSQL_TEST_AS_NVSQL") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// startups are the files each shell reads first, and how to start it so that it
// reads only those: with -d, zsh leaves out those of the system, which may ask something.
// READY says that it is listening.
var startups = map[string]struct {
	file, text string
	command    string
}{
	"bash": {"rc", "PS1='READY '\nbind 'set enable-bracketed-paste off'\nsource <($HOME/real completion bash)\n", "bash --rcfile rc -i"},
	"zsh":  {".zshrc", "PS1='READY '\nautoload -Uz compinit && compinit -u -D\nsource <($HOME/real completion zsh)\n", "zsh -d -i"},
	// The same script, as a file that zsh loads once it is needed.
	"zsh folder": {".zshrc", "PS1='READY '\nmkdir -p $HOME/lazy\n$HOME/real completion zsh > $HOME/lazy/_nvsql\nfpath=($HOME/lazy $fpath)\nautoload -Uz compinit && compinit -u -D\n", "zsh -d -i"},
	"fish":       {"fish/config.fish", "function fish_prompt; echo 'READY '; end\nset -g fish_greeting\nset -g fish_autosuggestion_enabled 0\n$HOME/real completion fish | source\n", "fish -i"},
}

// questions are what a shell may ask its terminal, with an answer. Fish does so
// before every prompt, and waits.
var questions = map[string]string{"\x1b[0c": "\x1b[?62c", "\x1b[6n": "\x1b[1;1R"}

// output is what a shell has written so far.
type output struct {
	mu       sync.Mutex
	text     bytes.Buffer
	answers  io.Writer
	answered map[string]int
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, err := o.text.Write(p)
	for question, answer := range questions {
		for o.answered[question] < bytes.Count(o.text.Bytes(), []byte(question)) {
			o.answered[question]++
			_, _ = io.WriteString(o.answers, answer)
		}
	}
	return n, err
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

// openShell starts a real shell in a terminal. Its nvsql suggests like ours, but
// also complains, which nobody may see, and only writes down the arguments it gets for anything else.
func openShell(t *testing.T, shell string) (io.Writer, *output, string) {
	t.Helper()
	for _, program := range []string{strings.Fields(startups[shell].command)[0], "script"} {
		if _, err := exec.LookPath(program); err != nil {
			if os.Getenv("NVSQL_REQUIRE_SHELLS") != "" {
				t.Fatal(err)
			}
			t.Skip(err)
		}
	}
	dir := t.TempDir()
	write := func(name, text string, mode os.FileMode) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// With the race detector a program waits a second before it exits.
	write("real", "#!/bin/sh\nGORACE=atexit_sleep_ms=0 NVSQL_TEST_AS_NVSQL=1 exec '"+self+"' \"$@\"\n", 0o700)
	var config strings.Builder
	for _, name := range names {
		config.WriteString("[[connections]]\nadapter = \"sqlite\"\nfile = \"x\"\nname = " + strconv.Quote(name) + "\n")
	}
	write("nvsql/config.toml", config.String(), 0o600)
	write("bin/nvsql", "#!/bin/sh\ncase $1 in __complete) echo Error: noise >&2; exec \"$HOME/real\" \"$@\";; esac\nprintf '<%s>' \"$@\" > \"$HOME/got.new\"; mv \"$HOME/got.new\" \"$HOME/got\"\n", 0o700)
	// Or fish makes completions from every man page, still at it when we clean up.
	write("fish/generated_completions/.keep", "", 0o600)
	startup := startups[shell]
	write(startup.file, startup.text, 0o600)

	// t.Context() ends before the cleanup, which needs script to be there.
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	command := exec.CommandContext(ctx, "script", "-qfec", "echo $$ > pid; exec "+startup.command, "/dev/null")
	command.Dir = dir
	command.Env = []string{
		"HOME=" + dir, "ZDOTDIR=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_DATA_HOME=" + dir, "XDG_CACHE_HOME=" + dir, "XDG_STATE_HOME=" + dir,
		"PATH=" + filepath.Join(dir, "bin") + ":" + os.Getenv("PATH"), "TERM=xterm", "LANG=C.UTF-8", "LC_ALL=C.UTF-8", "SHELL=/bin/sh",
	}
	command.WaitDelay = time.Second // the shell may outlive its terminal
	keys, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	shown := &output{answers: keys, answered: map[string]int{}}
	command.Stdout, command.Stderr = shown, shown
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// A shell that only loses its terminal still saves its history, into a folder
		// that is being deleted. This way it can't, and script ends after it.
		pid := shellIn(dir)
		if pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		stop := time.AfterFunc(5*time.Second, cancel)
		defer stop.Stop()
		_ = command.Wait()
		cancel()
		if pid <= 0 || syscall.Kill(pid, 0) == nil {
			t.Errorf("the shell is still there: process %d", pid)
		}
	})
	until(t, shown, "the prompt", func() bool { return strings.Contains(shown.String(), "READY") })
	return keys, shown, dir
}

// shellIn returns the process of the shell, or 0 if it never started.
func shellIn(dir string) int {
	text, _ := os.ReadFile(filepath.Join(dir, "pid"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
	return pid
}

func until(t *testing.T, shown *output, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never saw %s:\n%q", what, shown)
		}
	}
}

// The proof is in what arrives: type a little, press tab and enter, and compare
// the arguments.
func TestShellsComplete(t *testing.T) {
	lines := map[string]string{
		"pass\ts\twor\t":                 "<password><set><work>",
		"comp\tz\t":                      "<completion><zsh>",
		"--ver\t":                        "<--version>",
		"password delete tw\t":           "<password><delete><two words>",
		`password set two\ w` + "\t":     "<password><set><two words>",
		`password set "two w` + "\t":     "<password><set><two words>",
		"password set 'two w\t":          "<password><set><two words>",
		`password set "eu:p` + "\t":      "<password><set><eu:prod>",
		"password set eu:p\t":            "<password><set><eu:prod>",
		"password set k=\t":              "<password><set><k=v>",
		"password set me@\t":             "<password><set><me@host>",
		"password set it\t":              "<password><set><it's>",
		"password set quo\t":             `<password><set><quo"te>`,
		"password set bac\t":             `<password><set><back\slash>`,
		"password set \\`\t":             "<password><set><`touch pwned`>",
		"password set '$\t":              "<password><set><$(touch pwned)>",
		`password set \$` + "\t":         "<password><set><$(touch pwned)>",
		`password set \;` + "\t":         "<password><set><; touch pwned>",
		"password set ün\t":              "<password><set><ünï>",
		`password set \&` + "\t":         "<password><set><&bg>",
		"password set %\t":               "<password><set><%s>",
		"password set a\t":               "<password><set><a|b>",
		"password set wor\t extra":       "<password><set><work><extra>",
		"password set nothing-like-it\t": "<password><set><nothing-like-it>",
	}
	for shell := range startups {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			keys, shown, dir := openShell(t, shell)
			mine := maps.Clone(lines)
			if shell == "bash" { // for the others this starts a variable
				mine[`password set "$`+"\t"] = "<password><set><$(touch pwned)>"
			}
			for typed, want := range mine {
				got := filepath.Join(dir, "got")
				_ = os.Remove(got)
				before := len(shown.String())
				if _, err := io.WriteString(keys, "nvsql "+typed+"\r"); err != nil {
					t.Fatal(err)
				}
				until(t, shown, want, func() bool { _, err := os.Stat(got); return err == nil })
				if text, _ := os.ReadFile(got); string(text) != want {
					t.Errorf("%q gives %s, want %s\n%q", typed, text, want, shown.String()[before:])
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
				t.Error("a name was run")
			}
		})
	}
}

// A broken config must not write into the line that is being typed.
func TestShellsStayQuiet(t *testing.T) {
	for shell := range startups {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			keys, shown, dir := openShell(t, shell)
			if err := os.WriteFile(filepath.Join(dir, "nvsql", "config.toml"), []byte("[[["), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(keys, "nvsql password set wor\t\r"); err != nil {
				t.Fatal(err)
			}
			until(t, shown, "the arguments", func() bool {
				text, _ := os.ReadFile(filepath.Join(dir, "got"))
				return string(text) == "<password><set><wor>"
			})
			if text := shown.String(); strings.Contains(text, "Error") || strings.Contains(text, "config.toml") {
				t.Errorf("complains: %q", text)
			}
		})
	}
}

func TestPrintsScripts(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		f, err := runWith([]string{"completion", shell}, nil, "")
		if err != nil || !strings.Contains(f.out.String(), "__complete") || f.out.String() == cli.Usage()+"\n" {
			t.Errorf("%s: %v, %q", shell, err, f.out.String())
		}
	}
}
