package tui

import (
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Whoever starts nvsql turns signals into one event. A second handler would leave by a way
// of its own, and which one comes first is luck.
func TestSignalsHaveOneWay(t *testing.T) {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	term := openNeovim(t)
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		if err := syscall.Kill(os.Getpid(), s); err != nil {
			t.Fatal(err)
		}
		<-signals
	}
	time.Sleep(100 * time.Millisecond)
	term.typeKeys("istill here")
	term.waitFor("still here")
	term.hangUp()
	term.waitForExit()
	if logs := term.logs.String(); strings.Count(logs, "app.Exit") != 1 || strings.Contains(logs, "leave without") {
		t.Errorf("it didn't leave through app.Update: %s", logs)
	}
}

// Some terminals stop reading without going away, such as one behind a dead SSH connection.
// Then nobody sees anything any more, but text and history must not be lost.
func TestLeavingAStuckTerminal(t *testing.T) {
	term, state := typingWhileAQueryRuns(t)
	term.screen.mu.Lock()
	time.Sleep(100 * time.Millisecond) // for the program to notice
	term.hangUp()
	select {
	case err := <-term.done:
		if err != nil {
			t.Error(err)
		}
		term.done <- nil
	case <-time.After(3 * leavePatience):
		t.Error("still running")
	}
	term.screen.mu.Unlock()
	keptAll(t, state)
}

// The screen is gone by then, so whoever started nvsql gets to hear it.
func TestLeavingWithoutSavingIsAnError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write anything")
	}
	term, state := typingWhileAQueryRuns(t)
	file := filepath.Join(state.QueryDir, "work.sql")
	term.wait("the text in its file", func(string) bool { // it is saved every second
		text, _ := os.ReadFile(file)
		return strings.Contains(string(text), "half a")
	})
	for path, mode := range map[string]os.FileMode{file: 0o400, state.QueryDir: 0o500} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(state.QueryDir, 0o700) }) // or it can't be removed
	term.typeKeys(" thing")
	term.waitFor("half a thing")
	term.hangUp()
	err := <-term.done
	term.done <- nil
	if err == nil || !strings.Contains(err.Error(), file) {
		t.Errorf("says %v", err)
	}
}

// Bubble Tea ends by itself if it can't read the keyboard any more.
func TestLosingTheKeyboard(t *testing.T) {
	term, state := typingWhileAQueryRuns(t)
	if err := term.keyboard.(*io.PipeWriter).CloseWithError(errors.New("unplugged")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-term.done:
		if err == nil || !strings.Contains(err.Error(), "unplugged") {
			t.Errorf("says %v", err)
		}
		term.done <- nil
	case <-time.After(patience):
		t.Fatal("still running")
	}
	keptAll(t, state)
}
