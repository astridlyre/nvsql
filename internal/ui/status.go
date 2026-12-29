package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/theme"
)

// wordyWidth is how wide the status line must be to spell things out.
const wordyWidth = 60

// between separates the items of the status line.
const between = "   "

// connectionLabels say where a statement would run. Only an open connection
// gets the accent, because only then does anything run.
var connectionLabels = map[app.ConnectionStatus]struct {
	format string
	role   theme.Role
}{
	app.Disconnected:     {" no connection ", theme.Muted},
	app.FindingPassword:  {" %s … ", theme.Muted},
	app.AskingPassword:   {" %s ? ", theme.Muted},
	app.Connecting:       {" %s … ", theme.Muted},
	app.Connected:        {" %s ", theme.Accent},
	app.ConnectionFailed: {" ✗ %s ", theme.Error},
	app.Dropped:          {" ✗ %s ", theme.Error},
}

// statusBar shows the connection, then news or useful keys, and on the right
// how to find the other keys.
func statusBar(state app.State) string {
	t := state.Theme
	surface := style(t, theme.Surface)
	label, right, room := statusFrame(state)
	left := joinFitting(state, statusItems(state), room)
	switch {
	case app.Asking(state):
		left = question(state, left, room)
	case state.Saving.Open:
		left, _ = namePrompt(state, room)
	case state.Search.Open:
		left, _ = searchPrompt(state, room)
	case state.Notice != "" && state.PendingKeys == "":
		left = over(t, theme.Notice, theme.Surface).Render(ansi.Truncate(" "+grid.Clean(state.Notice)+" ", room, "…"))
	}
	gap := max(room-lipgloss.Width(left), 0)
	line := label + surface.Render("  ") + left + surface.Render(strings.Repeat(" ", gap+1)) +
		over(t, theme.Muted, theme.Surface).Render(right) + surface.Render(" ")
	return fit(line, state.Width)
}

// question asks whether to leave, delete or run something, as much of it as fits before the
// keys for the answer.
func question(state app.State, keys string, room int) string {
	asked, leaving := leavingQuestions[state.Confirmation.Leaving]
	if !leaving {
		asked = "Run " + grid.Clean(state.Confirmation.Summary)
	}
	if state.Confirmation.Deleting != "" {
		asked = "Delete " + grid.Clean(state.Confirmation.Summary)
	}
	space := room - lipgloss.Width(keys) - len(between+" ? ")
	text := " " + ansi.Truncate(asked, max(space, 0), "…") + "? "
	return over(state.Theme, theme.Notice, theme.Surface).Render(text) + style(state.Theme, theme.Surface).Render(between) + keys
}

// leavingQuestions ask whether an open transaction may go.
var leavingQuestions = map[app.Leaving]string{
	app.Quitting:      "Quit and roll back the open transaction",
	app.Switching:     "Switch and roll back the open transaction",
	app.Disconnecting: "Disconnect and roll back the transaction",
}

// transactionLabel tells that changes aren't committed yet. The question about
// that says so itself, and needs the room.
func transactionLabel(state app.State) string {
	if !app.InTransaction(state) || state.Confirmation.Leaving != "" {
		return ""
	}
	text := " ◆ in transaction "
	if state.Width < wordyWidth {
		text = " ◆ "
	}
	return over(state.Theme, theme.Notice, theme.Surface).Render(text)
}

func connectionLabel(state app.State) string {
	label := connectionLabels[state.Connection.Status]
	text := label.format
	if state.Connection.Status != app.Disconnected && len(state.Profiles) > 0 {
		text = fmt.Sprintf(label.format, ansi.Truncate(state.Profiles[state.Connection.Profile].Name, 24, "…"))
	}
	return over(state.Theme, label.role, theme.Surface).Render(text)
}

// statusItems are what is most useful to know now.
func statusItems(state app.State) []keymap.Entry {
	context := app.KeyContext(state)
	switch {
	case state.Keys:
		return []keymap.Entry{{Keys: "any key", Help: "closes this"}}
	case state.PendingKeys != "":
		return keymap.Next(keymap.Default, context, state.PendingKeys)
	}
	run := app.Shown(state)
	rows := len(run.Result.Rows)
	if !slices.Contains([]keymap.Context{keymap.Grid, keymap.Looking, keymap.Referring, keymap.Overview, keymap.History, keymap.Saved, keymap.Detail, keymap.Linked, keymap.Record}, context) {
		return keymap.Hints(keymap.Default, context)
	}
	if rows == 0 {
		useful := slices.DeleteFunc(slices.Clone(keymap.Default), func(b keymap.Binding) bool { return app.NeedsRows(b.Action) })
		return keymap.Hints(useful, context)
	}
	place := keymap.Entry{Help: fmt.Sprintf("row %s of %s", grid.Digits(run.Row+1), grid.Digits(rows))}
	return append([]keymap.Entry{place}, keymap.Hints(keymap.Default, context)...)
}

func statusRight(state app.State) string {
	if state.Keys {
		return ""
	}
	if state.PendingKeys != "" {
		return state.PendingKeys
	}
	var items []string
	if state.Zoomed {
		items = append(items, "zoomed")
	}
	if keymap.Resolve(keymap.Default, app.KeyContext(state), "ctrl+w", "?").Action == keymap.ShowKeys {
		items = append(items, "ctrl+w ? keys")
	}
	return strings.Join(items, between)
}

// joinFitting draws as many leading items as fit in width cells.
func joinFitting(state app.State, items []keymap.Entry, width int) string {
	key := style(state.Theme, theme.Surface).Bold(true)
	help := over(state.Theme, theme.Muted, theme.Surface)
	var joined strings.Builder
	used := 0
	for i, item := range items {
		gap := ""
		if i > 0 {
			gap = between
		}
		text := item.Help
		if item.Keys != "" {
			text = " " + text
		}
		used += lipgloss.Width(gap + item.Keys + text)
		if used > width {
			break
		}
		joined.WriteString(help.Render(gap) + key.Render(item.Keys) + help.Render(text))
	}
	return joined.String()
}

// statusFrame returns what is at both ends of the status line, and the room
// between them.
func statusFrame(state app.State) (label, right string, room int) {
	label, right = connectionLabel(state)+transactionLabel(state), statusRight(state)
	room = state.Width - lipgloss.Width(label)
	if room < len(right)+4 {
		right = ""
	}
	return label, right, max(room-lipgloss.Width(right)-4, 0) // two spaces before, and one around the right
}

// nameRoom is what a prompt leaves for the name at least, if there is any way.
const nameRoom = 12

// namePrompt asks for the name of a file. The cursor is a cell in it, or
// negative if there is none.
func namePrompt(state app.State, room int) (text string, cursor int) {
	saving := state.Saving
	notice, surface := over(state.Theme, theme.Notice, theme.Surface), style(state.Theme, theme.Surface)
	if saving.Exists {
		keys := joinFitting(state, statusItems(state), room)
		space := max(room-lipgloss.Width(keys)-len(between+" Replace ? "), 0)
		name := lastCells(grid.Clean(saving.Name.Text), space)
		return notice.Render(" Replace "+name+"? ") + surface.Render(between) + keys, -1
	}

	question := " Save query as "
	if saving.Query.Text == "" {
		question = " Export " + exportedRows(state) + " as " + strings.ToUpper(string(saving.Format)) + " to "
	}
	news := saving.Problem
	if len(saving.Folders) > 0 {
		news = grid.Clean(strings.Join(saving.Folders, "/  ") + "/")
	}
	news = ansi.Truncate(grid.Clean(news), room/3, "…")
	reserved := 0
	if news != "" {
		reserved = lipgloss.Width(between + news)
	}
	if room-lipgloss.Width(question+" ")-reserved < nameRoom {
		question = ""
	}
	if room-reserved < nameRoom {
		news, reserved = "", 0
	}
	if question != "" {
		text = notice.Render(question) + surface.Render(" ")
	}

	// What is around the cursor stays in sight, and it has a cell of its own at
	// the end. Of what comes after it, the file's ending matters most.
	space := max(room-lipgloss.Width(text)-reserved-1, 0)
	name, at := editedLine(saving.Name, space)
	cursor = lipgloss.Width(text) + at
	text += surface.Render(name)
	if news != "" {
		return text + surface.Render(between+news), cursor
	}
	keys := joinFitting(state, statusItems(state), room-lipgloss.Width(text)-len(between))
	if keys == "" {
		return text, cursor
	}
	return text + surface.Render(between) + keys, cursor
}

// lastCells crops a text from the left, and shows that it did.
func lastCells(text string, width int) string {
	extra := lipgloss.Width(text) - width
	if extra <= 0 {
		return text
	}
	if width < 1 {
		return ""
	}
	cropped := ansi.TruncateLeft(text, extra+1, "")
	if lipgloss.Width(cropped) >= width { // half of a wide letter
		cropped = ansi.TruncateLeft(text, extra+2, "")
	}
	return "…" + cropped
}

// exportedRows says how many rows the file is going to have.
func exportedRows(state app.State) string {
	source := state.Saving.Source
	switch rows := grid.Count(len(source.Result.Rows), "row"); {
	case source.Statement != "" && source.Run == state.Run.ID && state.Run.Total > 0:
		return grid.Count(state.Run.Total, "row")
	case source.Statement != "":
		return "all rows"
	case source.Result.Truncated:
		return "only the first " + rows
	default:
		return rows
	}
}
