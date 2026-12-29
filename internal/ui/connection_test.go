package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/theme"
)

// after is how it looks once something has been loading for so many ticks.
func after(ticks int, load app.Load, connection app.Connection) app.State {
	state := working(app.Query)
	state.Connection = connection
	state.Waits = map[app.Load]app.Wait{load: {Ticks: ticks}}
	return state
}

func TestConnectionLabel(t *testing.T) {
	connecting := app.Connection{Status: app.Connecting}
	preparing := app.Connection{Status: app.Connecting, Preparing: true, Reopening: true}
	pause := app.Connection{Status: app.Dropped, Attempt: 3} // three seconds
	for _, tt := range []struct {
		name  string
		state app.State
		want  string
	}{
		{"connected", after(0, "", app.Connection{Status: app.Connected}), " ● work "},
		{"at once there is no telling", after(1, app.LoadingConnection, connecting), " … work "},
		{"connecting", after(2, app.LoadingConnection, connecting), " ⠋ work  connecting "},
		{"it moves", after(3, app.LoadingConnection, connecting), " ⠙ work  connecting "},
		{"nearly long", after(29, app.LoadingConnection, connecting), " ⠧ work  connecting "},
		{"long", after(30, app.LoadingConnection, connecting), " ⠇ work  connecting, 3 s "},
		{"the setup command", after(125, app.LoadingConnection, preparing), " ⠸ work  running the setup command, 12 s "},
		{"after it", after(125, app.LoadingConnection, app.Connection{Status: app.Connecting, Reopening: true}), " ⠸ work  reconnecting, 12 s "},
		{"by itself, so no flicker", after(0, app.LoadingConnection, app.Connection{Status: app.Connecting, Reopening: true, Attempt: 2}), " … work  reconnecting "},
		{"the keyring", after(5, app.LoadingConnection, app.Connection{Status: app.FindingPassword}), " ⠸ work  asking the keyring "},
		{"a password", after(0, "", app.Connection{Status: app.AskingPassword}), " ? work  needs a password "},
		{"a pause begins", after(0, app.LoadingRetry, pause), " ✗ work  trying again in 3 s "},
		{"a pause goes on", after(9, app.LoadingRetry, pause), " ✗ work  trying again in 3 s "},
		{"a second later", after(10, app.LoadingRetry, pause), " ✗ work  trying again in 2 s "},
		{"nearly over", after(29, app.LoadingRetry, pause), " ✗ work  trying again in 1 s "},
		{"over", after(99, app.LoadingRetry, pause), " ✗ work  trying again in 1 s "},
		{"failed", after(0, "", app.Connection{Status: app.ConnectionFailed}), " ✗ work  could not connect "},
		{"dropped", after(0, "", app.Connection{Status: app.Dropped}), " ✗ work  connection lost "},
		{"none", after(0, "", app.Connection{}), " no connection "},
	} {
		if got := ansi.Strip(connectionLabel(tt.state)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// What the user has to answer or read comes first.
func TestConnectionWordsGiveWay(t *testing.T) {
	for name, change := range map[string]func(*app.State){
		"narrow":       func(s *app.State) { s.Width = 45 },
		"a question":   func(s *app.State) { s.Confirmation.Statement = "x" },
		"a file name":  func(s *app.State) { s.Saving.Open = true },
		"a search":     func(s *app.State) { s.Search.Open = true },
		"a filter":     func(s *app.State) { s.Detail.Open, s.Detail.Filter.Open = true, true },
		"a message":    func(s *app.State) { s.Notice = "Still connecting." },
		"keys pending": func(s *app.State) { s.PendingKeys = "ctrl+w" },
	} {
		state := after(50, app.LoadingConnection, app.Connection{Status: app.Connecting, Preparing: true})
		change(&state)
		if got := ansi.Strip(connectionLabel(state)); got != " ⠇ work " {
			t.Errorf("%s: %q", name, got)
		}
	}
	// Whatever the width and the name, the line fits, and the useful part stays.
	for width := 1; width < 160; width++ {
		for _, name := range []string{"x", "a\x1b[2J name", strings.Repeat("日本", 20)} {
			state := after(9999, app.LoadingConnection, app.Connection{Status: app.Connecting, Preparing: true})
			state.Width = width
			state.Profiles[0].Name = name
			label := connectionLabel(state)
			if got := statusBar(state); lipgloss.Width(got) != width || strings.Contains(got, "\x1b[2J") {
				t.Fatalf("width %d, %q: %q", width, name, got)
			}
			if long := strings.Contains(ansi.Strip(label), "setup"); long && lipgloss.Width(label) > width*3/5 || !long && width >= 120 {
				t.Fatalf("width %d, %q: %q", width, name, ansi.Strip(label))
			}
		}
	}
}

// Every status needs a mark and a look, or it would show as something else.
func TestEveryStatusHasALook(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	for _, status := range []app.ConnectionStatus{app.FindingPassword, app.AskingPassword, app.Connecting, app.Connected, app.ConnectionFailed, app.Dropped} {
		state := after(0, "", app.Connection{Status: status})
		state.Theme = light
		label := connectionLabel(state)
		if connectionMarks[status] == "" || label != over(light, connectionRoles[status], theme.Surface).Render(ansi.Strip(label)) || connectionRoles[status] == "" {
			t.Errorf("%s: %q", status, label)
		}
	}
}
