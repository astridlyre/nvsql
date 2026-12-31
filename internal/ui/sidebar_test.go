package ui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/theme"
)

func TestDrawSidebar(t *testing.T) {
	profiles := []config.Profile{{Name: "work"}, {Name: "a very long connection name"}, {Name: "local"}}
	draw := func(connection app.Connection, choosing bool) string {
		state := app.New(profiles...)
		state.Selected.Profile, state.Connection, state.Choice.Open = 1, connection, choosing
		return strings.TrimRight(ansi.Strip(drawSidebar(state, 18, 12)), " \n")
	}
	tests := []struct {
		name       string
		connection app.Connection
		choosing   bool
		want       string
	}{
		{name: "nothing open", want: "" +
			"Connections\n  work\n  a very long con…\n  local"},
		{name: "connected", connection: app.Connection{Status: app.Connected}, want: "" +
			"work"},
		{name: "switching", connection: app.Connection{Status: app.Connected}, choosing: true, want: "" +
			"Connections\n● work\n  a very long con…\n  local"},
		{name: "a long name", connection: app.Connection{Status: app.Connected, Profile: 1}, want: "a very long conne…"},
		{name: "lost", connection: app.Connection{Status: app.Dropped, Problem: "gone"}, want: "" +
			"work  ✗\n\ngone\nctrl+l connects\nagain"},
		{name: "connecting again", connection: app.Connection{Status: app.Connecting, Reopening: true}, want: "" +
			"work  …\n\nReconnecting,\nctrl+c stops"},
		{name: "connecting", connection: app.Connection{Status: app.Connecting, Profile: 1}, want: "" +
			"Connections\n  work\n… a very long con…\n  local\n\nConnecting, ctrl+c\nstops"},
		{name: "failed, with a long reason", connection: app.Connection{Status: app.ConnectionFailed, Profile: 2, Problem: "connection refused by the server"}, want: "" +
			"Connections\n  work\n  a very long con…\n✗ local\n\nconnection refused\nby the server"},
		{name: "asking", connection: app.Connection{Status: app.AskingPassword, Typed: db.NewSecret("日本x")}, want: "" +
			"Connections\n? work\n  a very long con…\n  local\n\nPassword:\n•••"},
		{name: "asking again", connection: app.Connection{Status: app.AskingPassword, Problem: "access denied"}, want: "" +
			"Connections\n? work\n  a very long con…\n  local\n\naccess denied\nPassword:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var lines []string
			for line := range strings.SplitSeq(draw(tt.connection, tt.choosing), "\n") {
				lines = append(lines, strings.TrimRight(line, " "))
			}
			if got := strings.Join(lines, "\n"); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestDrawSidebarWithoutConnections(t *testing.T) {
	state := app.New()
	state.ConfigPath = "/home/me/.config/nvsql/config.toml"
	got := strings.ReplaceAll(ansi.Strip(drawSidebar(state, 18, 12)), "\n", "")
	if !strings.Contains(strings.ReplaceAll(got, " ", ""), state.ConfigPath) {
		t.Errorf("does not say where to add one:\n%s", got)
	}
}

// Whatever the size, the selection and the password prompt must be visible,
// and nothing may be too wide.
func TestSidebarKeepsTheImportantPartsVisible(t *testing.T) {
	profiles := make([]config.Profile, 40)
	for i := range profiles {
		profiles[i].Name = fmt.Sprintf("db-%02d", i)
	}
	for _, status := range []app.ConnectionStatus{app.Disconnected, app.AskingPassword, app.ConnectionFailed} {
		for selected := range profiles {
			for height := 4; height < 50; height += 3 {
				state := app.New(profiles...)
				state.Selected.Profile = selected
				state.Connection = app.Connection{Status: status, Problem: strings.Repeat("long story ", 20), Typed: db.NewSecret(strings.Repeat("x", 100))}
				got := ansi.Strip(drawSidebar(state, 18, height))
				lines := strings.Split(got, "\n")
				if len(lines) > height {
					t.Fatalf("height %d: %d lines", height, len(lines))
				}
				for _, line := range lines {
					if lipgloss.Width(line) > 18 {
						t.Fatalf("too wide: %q", line)
					}
				}
				if !strings.Contains(got, fmt.Sprintf(" db-%02d", selected)) {
					t.Fatalf("%s, height %d: selected %d is out of sight:\n%s", status, height, selected, got)
				}
				if status == app.AskingPassword && !strings.Contains(got, "Password:") {
					t.Fatalf("height %d: no prompt:\n%s", height, got)
				}
			}
		}
	}
}

// The current connection stands out even while another one is selected.
func TestCurrentConnectionStandsOut(t *testing.T) {
	state := working(app.Query)
	state.Choice.Open = true
	header, muted := style(state.Theme, theme.Header), style(state.Theme, theme.Muted)
	got := strings.Split(drawSidebar(state, 20, 10), "\n")
	if want := lipgloss.NewStyle().Bold(true).Render("● work"); got[1] != want {
		t.Errorf("current: %q, want %q", got[1], want)
	}
	if want := muted.Render("  staging"); got[2] != want {
		t.Errorf("other: %q, want %q", got[2], want)
	}
	state.Focus = app.Sidebar
	if got := drawSidebar(state, 20, 10); !strings.HasPrefix(got, header.Render("Connections")) {
		t.Errorf("focus doesn't show in the heading: %q", got)
	}
	state.Choice.Open = false
	if got := drawSidebar(state, 20, 10); !strings.HasPrefix(got, header.Render("work")) {
		t.Errorf("nor in the name of the connection: %q", got)
	}
	state.Connection = app.Connection{}
	state.Selected.Profile = 1
	if got := strings.Split(drawSidebar(state, 20, 10), "\n")[1]; got != muted.Render("  work") {
		t.Errorf("without a connection: %q", got)
	}
}

func treeState() app.State {
	state := working(app.Sidebar)
	state.Schema = db.Schema{Current: "shop", Others: "Other databases", Tables: []db.Table{
		{Namespace: "shop", Name: "customers", Columns: []db.Column{{Name: "id", Type: "int"}, {Name: "evil\x1b[2J", Type: "varchar(20)"}}},
		{Namespace: "shop", Name: "orders"}, {Namespace: "shop", Name: "recent", View: true}, {Namespace: "mysql", Name: "user"},
	}, Objects: []db.Object{{Namespace: "shop", Kind: db.Event, Name: "nightly"}}}
	state.Selected = app.Node{Namespace: "shop", Group: "Tables", Name: "customers"}
	state.Opened = map[app.Node]bool{state.Selected: true}
	return state
}

func TestDrawTree(t *testing.T) {
	want := `work
  Tables  2
    customers
      id  int
      evil␛[2J  varch…
    orders
  Views  1
  Events  1
  Other databases  1`
	got := strings.Split(ansi.Strip(drawSidebar(treeState(), 22, 15)), "\n")
	for i := range got {
		got[i] = strings.TrimRight(got[i], " ")
	}
	if strings.Join(got, "\n") != want {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
	if blue := colored(treeState(), theme.Selection); len(blue) != 1 || strings.TrimSpace(blue[0]) != "customers" {
		t.Errorf("selected: %q", blue)
	}
}

// Scrolling must not jump: the list stays where it was while the selection is
// in sight.
func TestTreeKeepsItsPlace(t *testing.T) {
	state := treeState()
	state.SidebarTop = 1
	if got := ansi.Strip(drawSidebar(state, 22, 6)); !strings.HasPrefix(got, "work\n    customers") {
		t.Errorf("got:\n%s", got)
	}
}

func TestTitleIsHarmless(t *testing.T) {
	state := app.New(config.Profile{Name: "a\x1b[2Jb"})
	state.Connection.Status = app.Connected
	if got := drawSidebar(state, 20, 10); !strings.Contains(got, "a␛[2Jb") {
		t.Errorf("got %q", got)
	}
}

// The user has to see what goes on and how to stop it.
func TestConnectionNews(t *testing.T) {
	for name, tt := range map[string]struct {
		connection app.Connection
		want       string
	}{
		"connecting":   {app.Connection{Status: app.Connecting}, "Connecting, ctrl+c stops"},
		"keyring":      {app.Connection{Status: app.FindingPassword}, "Asking the keyring, ctrl+c stops"},
		"reconnecting": {app.Connection{Status: app.Connecting, Reopening: true}, "Reconnecting, ctrl+c stops"},
		"dropped":      {app.Connection{Status: app.Dropped, Problem: "gone"}, "gone\nctrl+l connects again"},
		"in a pause":   {app.Connection{Status: app.Dropped, Problem: "gone", Attempt: 2}, "gone\nTrying again in 1 s, ctrl+c stops"},
		"evil":         {app.Connection{Status: app.ConnectionFailed, Problem: "a\x1b[2J\nb"}, "a␛[2J\nb"},
		"fine":         {app.Connection{Status: app.Connected}, ""},
		"maybe wrong":  {app.Connection{Status: app.Connected, Unverified: true}, unverified},
		"no longer":    {app.Connection{Status: app.Connecting, Unverified: true}, "Connecting, ctrl+c stops"},
	} {
		if got := sidebarNews(app.State{Connection: tt.connection}); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
	partial := app.State{Connection: app.Connection{Status: app.Connected}, Schema: db.Schema{Partial: true}}
	if got := sidebarNews(partial); got != "Not all tables are listed: there are too many" {
		t.Errorf("too many tables: %q", got)
	}
	partial.Connection.Unverified = true
	if got := sidebarNews(partial); got != "Not all tables are listed: there are too many\n"+unverified {
		t.Errorf("both: %q", got)
	}
	partial.Connection = app.Connection{Status: app.Dropped, Problem: "gone", Unverified: true}
	if got := sidebarNews(partial); !strings.HasPrefix(got, "gone\n") {
		t.Errorf("a lost connection matters more: %q", got)
	}
	setup := app.State{Connection: app.Connection{Status: app.Connecting, Preparing: true}}
	if got := sidebarNews(setup); got != "Running the setup command, ctrl+c stops" {
		t.Errorf("setup: %q", got)
	}
}
