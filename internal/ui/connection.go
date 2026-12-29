package ui

import (
	"fmt"
	"math"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/theme"
)

// connectionMarks show the status of a connection in one character.
var connectionMarks = map[app.ConnectionStatus]string{
	app.FindingPassword:  "…",
	app.AskingPassword:   "?",
	app.Connecting:       "…",
	app.Connected:        "●",
	app.ConnectionFailed: "✗",
	app.Dropped:          "✗",
}

// connectionRoles say how the status line shows where a statement would run. Only
// an open connection gets the accent, because only then does anything run.
var connectionRoles = map[app.ConnectionStatus]theme.Role{
	app.Disconnected:     theme.Muted,
	app.FindingPassword:  theme.Muted,
	app.AskingPassword:   theme.Muted,
	app.Connecting:       theme.Muted,
	app.Connected:        theme.Accent,
	app.ConnectionFailed: theme.Error,
	app.Dropped:          theme.Error,
}

// connectionStage says in a few words what the connection is doing, or what is
// wrong with it. If all is well it is empty.
func connectionStage(state app.State) string {
	c := state.Connection
	if left, waiting := app.Pause(state); waiting {
		return fmt.Sprintf("trying again in %d s", max(int(math.Ceil(left.Seconds())), 1))
	}
	switch c.Status {
	case app.FindingPassword:
		return "asking the keyring"
	case app.AskingPassword:
		return "needs a password"
	case app.Connecting:
		switch {
		case c.Preparing:
			return "running the setup command"
		case c.Reopening:
			return "reconnecting"
		}
		return "connecting"
	case app.ConnectionFailed:
		return "could not connect"
	case app.Dropped:
		return "connection lost"
	case app.Disconnected, app.Connected:
	}
	return ""
}

// telling is how many seconds go by before we say how many it were.
const telling = 3

// connectionWords are the stage as the status line shows it. Most connections open
// so fast that words would only flash up.
func connectionWords(state app.State) string {
	words := connectionStage(state)
	c := state.Connection
	if c.Status != app.FindingPassword && c.Status != app.Connecting {
		return words
	}
	if _, slow := app.Loader(state, app.LoadingConnection); !slow && c.Attempt == 0 {
		return ""
	}
	if waited := int(app.Waited(state, app.LoadingConnection).Seconds()); waited >= telling {
		words += fmt.Sprintf(", %d s", waited)
	}
	return words
}

// connectionLabel shows the connection at the start of the status line. What it
// is doing shows as long as nothing else needs the room.
func connectionLabel(state app.State) string {
	c := state.Connection
	look := over(state.Theme, connectionRoles[c.Status], theme.Surface)
	if c.Status == app.Disconnected || c.Profile >= len(state.Profiles) {
		return look.Render(" no connection ")
	}
	mark := loader(state, app.LoadingConnection, connectionMarks[c.Status])
	short := " " + mark + " " + ansi.Truncate(grid.Clean(state.Profiles[c.Profile].Name), 24, "…") + " "
	words := connectionWords(state)
	needed := app.Asking(state) || state.Saving.Open || state.Search.Open || app.Filtering(state) || state.Notice != "" || state.PendingKeys != ""
	if long := short + " " + words + " "; words != "" && !needed && lipgloss.Width(long) <= state.Width*3/5 {
		return look.Render(long)
	}
	return look.Render(short)
}
