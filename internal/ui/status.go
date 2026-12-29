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
}

// statusBar shows the connection, then news or useful keys, and on the right
// how to find the other keys.
func statusBar(state app.State) string {
	t := state.Theme
	surface := style(t, theme.Surface)
	label := connectionLabel(state)
	room := state.Width - lipgloss.Width(label)

	right := statusRight(state)
	if room < len(right)+4 {
		right = ""
	}
	room = max(room-lipgloss.Width(right)-4, 0) // two spaces before, and one around the right

	left := joinFitting(state, statusItems(state), room)
	if app.Asking(state) {
		left = question(state, left, room)
	}
	if state.Notice != "" && state.PendingKeys == "" {
		left = over(t, theme.Notice, theme.Surface).Render(ansi.Truncate(" "+grid.Clean(state.Notice)+" ", room, "…"))
	}
	gap := max(room-lipgloss.Width(left), 0)
	line := label + surface.Render("  ") + left + surface.Render(strings.Repeat(" ", gap+1)) +
		over(t, theme.Muted, theme.Surface).Render(right) + surface.Render(" ")
	return fit(line, state.Width)
}

// question asks whether to run a statement, as much of it as fits before the
// keys for the answer.
func question(state app.State, keys string, room int) string {
	space := room - lipgloss.Width(keys) - len(between+" Run ? ")
	text := " Run " + ansi.Truncate(grid.Clean(state.Confirmation.Summary), max(space, 0), "…") + "? "
	return over(state.Theme, theme.Notice, theme.Surface).Render(text) + style(state.Theme, theme.Surface).Render(between) + keys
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
	if context != keymap.Grid && context != keymap.Detail {
		return keymap.Hints(keymap.Default, context)
	}
	if rows == 0 {
		useful := slices.DeleteFunc(slices.Clone(keymap.Default), func(b keymap.Binding) bool { return app.Copies(b.Action) })
		return keymap.Hints(useful, context)
	}
	place := keymap.Entry{Help: fmt.Sprintf("row %s of %s", digits(run.Row+1), digits(rows))}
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
