package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/theme"
)

func inTransaction(width int) app.State {
	state := working(app.Query)
	state.Width, state.Connection.Transaction = width, db.OpenTransaction
	return state
}

func bottomLine(state app.State) string {
	lines := strings.Split(Render(state), "\n")
	return lines[len(lines)-1]
}

func TestTransactionShows(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	state := inTransaction(80)
	state.Theme = light
	if got := bottomLine(state); !strings.HasPrefix(plain(got), " ● work  ◆ in transaction ") || !strings.Contains(transactionLabel(state), over(light, theme.Notice, theme.Surface).Render(" ◆ in transaction ")) {
		t.Errorf("got %q", got)
	}
	state.Connection.Transaction = db.NoTransaction
	if got := bottomLine(state); strings.Contains(got, "◆") {
		t.Errorf("without one: %q", got)
	}
	for width := 10; width < 120; width++ {
		for _, leaving := range []app.Leaving{"", app.Quitting, app.Switching, app.Disconnecting} {
			state := inTransaction(width)
			state.Confirmation.Leaving = leaving
			got := bottomLine(state)
			if lipgloss.Width(got) != width || width >= 40 && leaving == "" && (!strings.Contains(got, "◆") || strings.Contains(got, "in transaction") != (width >= wordyWidth)) {
				t.Fatalf("width %d, %q: %q", width, leaving, plain(got))
			}
		}
	}
}

func TestAskingBeforeLeaving(t *testing.T) {
	for leaving, want := range map[app.Leaving]string{
		app.Quitting:      " Quit and roll back the open transaction?    y roll back   n stay",
		app.Disconnecting: " Disconnect and roll back the transaction?    y roll back   n stay",
		app.Switching:     " Switch and roll back the open transaction?    y roll back   n stay",
	} {
		state := inTransaction(80)
		state.Confirmation.Leaving = leaving
		if got := plain(bottomLine(state)); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", leaving, got, want)
		}
	}
}

func TestAFailedTransactionShows(t *testing.T) {
	light, _ := theme.BuiltIn("light")
	for width := 40; width < 120; width++ {
		state := inTransaction(width)
		state.Theme, state.Connection.Transaction = light, db.FailedTransaction
		want := " ◆ transaction failed, rollback needed "
		if width < wordyWidth {
			want = " ◆ failed "
		}
		if got := bottomLine(state); !strings.Contains(plain(got), want) || lipgloss.Width(got) != width {
			t.Fatalf("width %d: %q", width, plain(got))
		}
		if label := over(light, theme.Error, theme.Surface).Render(want); transactionLabel(state) != label {
			t.Fatalf("width %d: %q", width, transactionLabel(state))
		}
	}
	for leaving, want := range map[app.Leaving]string{
		app.Quitting: " Quit and end the failed transaction? ", app.Switching: " Switch and end the failed transaction? ",
	} {
		state := inTransaction(80)
		state.Connection.Transaction, state.Confirmation.Leaving = db.FailedTransaction, leaving
		if got := plain(bottomLine(state)); !strings.Contains(got, want) {
			t.Errorf("%s: %q", leaving, got)
		}
	}
}
