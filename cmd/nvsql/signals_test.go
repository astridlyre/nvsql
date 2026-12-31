package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// However nvsql is told to go, what was typed is in its file, and the setup command is gone.
// This is the real program, with real signals in a real terminal.
func TestSignals(t *testing.T) {
	for _, program := range []string{"script", "nvim", "pgrep"} {
		if _, err := exec.LookPath(program); err != nil {
			if os.Getenv("NVSQL_REQUIRE_SHELLS") != "" {
				t.Fatal(err)
			}
			t.Skip(err)
		}
	}
	signalled := func(s syscall.Signal) func(nvsql int, terminal *exec.Cmd) error {
		return func(nvsql int, _ *exec.Cmd) error { return syscall.Kill(nvsql, s) }
	}
	for name, end := range map[string]func(nvsql int, terminal *exec.Cmd) error{
		"terminated": signalled(syscall.SIGTERM), "interrupted": signalled(syscall.SIGINT), "hung up": signalled(syscall.SIGHUP),
		"killed":        signalled(syscall.SIGKILL), // then a guard stops the setup command
		"terminal gone": func(_ int, terminal *exec.Cmd) error { return terminal.Process.Kill() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			config := "theme = \"light\"\n[[connections]]\nname = \"s\"\nadapter = \"sqlite\"\nfile = \"" + dir + "/x.db\"\nsetup = \"echo $$ > " + dir + "/setup; exec sleep 600\"\n"
			for path, text := range map[string]string{"nvsql/config.toml": config, "x.db": ""} {
				path = filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			terminal := exec.CommandContext(context.WithoutCancel(t.Context()), "script", "-qfec", "stty cols 90 rows 24; echo $$ > pid; exec '"+self+"'", "/dev/null")
			terminal.Dir = dir
			terminal.Env = []string{
				"HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_DATA_HOME=" + dir + "/data", "XDG_STATE_HOME=" + dir + "/state", "XDG_CACHE_HOME=" + dir + "/cache",
				"PATH=" + os.Getenv("PATH"), "TERM=xterm-256color", "LANG=C.UTF-8", "SHELL=/bin/sh", "NVSQL_TEST_AS_NVSQL=1", "GORACE=atexit_sleep_ms=0",
			}
			terminal.WaitDelay = time.Second
			keys, err := terminal.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			shown := &output{answers: keys, answered: map[string]int{}}
			terminal.Stdout, terminal.Stderr = shown, shown
			if err := terminal.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				for _, file := range []string{"pid", "setup"} { // only if the test has failed
					if pid := processIn(dir, file); pid > 0 {
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
				_ = terminal.Process.Kill()
				_ = terminal.Wait()
			})
			see := func(text string) {
				t.Helper()
				until(t, shown, text, func() bool { return strings.Contains(shown.String(), text) })
			}
			press := func(typed string) {
				t.Helper()
				if _, err := keys.Write([]byte(typed)); err != nil {
					t.Fatal(err)
				}
			}
			see("connect")
			press("\r")
			until(t, shown, "the setup command", func() bool { return processIn(dir, "setup") > 0 })
			press("\x17l")
			see("explain")
			press("i\x1b[200~select 8675309\x1b[201~")
			see("8675309") // not saved yet
			nvsql, setup := processIn(dir, "pid"), processIn(dir, "setup")
			if nvsql <= 0 || setup <= 0 || syscall.Kill(setup, 0) != nil {
				t.Fatalf("nvsql is process %d, its setup command %d", nvsql, setup)
			}
			started := childrenOf(t, nvsql)
			if len(started) < 2 { // Neovim and the setup command
				t.Fatalf("nvsql has only started %v", started)
			}
			saved := func() bool {
				text, err := os.ReadFile(filepath.Join(dir, "data/nvsql/queries/s.sql"))
				return err == nil && strings.TrimSpace(string(text)) == "select 8675309"
			}
			if name == "killed" { // nobody can ask Neovim to save then, so only what it saves every second is sure
				until(t, shown, "the text in its file", saved)
			}
			if err := end(nvsql, terminal); err != nil {
				t.Fatal(err)
			}
			// Neovim may outlive nvsql for a moment, to save the text.
			until(t, shown, "the end of all", func() bool {
				return !slices.ContainsFunc(append(started, nvsql, setup), func(pid int) bool { return syscall.Kill(pid, 0) == nil })
			})
			if !saved() {
				t.Error("the text is gone")
			}
		})
	}
}

// processIn returns the process that has written its number into a file, or 0.
func processIn(dir, file string) int {
	text, _ := os.ReadFile(filepath.Join(dir, file))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
	return pid
}

// childrenOf returns the processes that another one has started.
func childrenOf(t *testing.T, parent int) []int {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "pgrep", "-P", strconv.Itoa(parent)).Output() //nolint:gosec // only a number
	if err != nil {
		t.Fatal(err)
	}
	var children []int
	for text := range strings.FieldsSeq(string(out)) {
		pid, err := strconv.Atoi(text)
		if err != nil {
			t.Fatal(err)
		}
		children = append(children, pid)
	}
	return children
}
