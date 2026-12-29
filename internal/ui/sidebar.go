package ui

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/theme"
)

// connectionMarks show the status of a connection in one character.
var connectionMarks = map[app.ConnectionStatus]string{
	app.FindingPassword:  "…",
	app.AskingPassword:   "?",
	app.Connecting:       "…",
	app.Connected:        "●",
	app.ConnectionFailed: "✗",
}

// connectionNews says more about a status that will not last.
var connectionNews = map[app.ConnectionStatus]string{
	app.FindingPassword: "Asking the keyring",
	app.Connecting:      "Connecting",
}

// minHeightForHeading leaves room for the list and a question below it.
const minHeightForHeading = 6

// drawSidebar lists the connections, with news about the current one below.
func drawSidebar(state app.State, width, height int) string {
	if len(state.Profiles) == 0 {
		return ansi.Wrap("No connections yet. Add one to "+state.ConfigPath+", see nvsql --help.", width, "")
	}
	var lines []string
	if height >= minHeightForHeading {
		lines = []string{heading(state, app.Sidebar, "Connections")}
	}
	news := newsLines(state.Connection, width, (height-len(lines))/2)
	lines = append(lines, listLines(state, width, height-len(lines)-len(news))...)
	return strings.Join(append(lines, news...), "\n")
}

// listLines draws as many connections as fit, the selected one among them.
func listLines(state app.State, width, height int) []string {
	height = max(height, 1)
	first := 0
	if state.Selected >= height {
		first = state.Selected - height + 1
	}
	var lines []string
	for i := first; i < min(first+height, len(state.Profiles)); i++ {
		mark := connectionMarks[state.Connection.Status]
		if mark == "" || i != state.Connection.Profile {
			mark = " "
		}
		line := ansi.Truncate(mark+" "+state.Profiles[i].Name, width, "…")
		switch {
		case i == state.Selected && state.Focus == app.Sidebar:
			line = style(state.Theme, theme.Selection).Render(fit(line, width))
		case mark != " ":
			line = lipgloss.NewStyle().Bold(true).Render(line)
		default:
			line = style(state.Theme, theme.Muted).Render(line)
		}
		lines = append(lines, line)
	}
	return lines
}

// newsLines describes the connection in at most height lines, starting with an
// empty one. A long problem is cut short rather than the password prompt.
func newsLines(c app.Connection, width, height int) []string {
	var prompt []string
	if c.Status == app.AskingPassword {
		typed := utf8.RuneCountInString(c.Typed.Reveal())
		prompt = []string{"Password:", strings.Repeat("•", min(typed, width))}
	}
	var lines []string
	if text := connectionNews[c.Status] + c.Problem; text != "" {
		lines = strings.Split(ansi.Wrap(text, width, ""), "\n")
	}
	if room := max(height-1-len(prompt), 0); len(lines) > room {
		lines = lines[:room]
	}
	lines = append(lines, prompt...)
	if len(lines) == 0 {
		return nil
	}
	return append([]string{""}, lines...)
}
