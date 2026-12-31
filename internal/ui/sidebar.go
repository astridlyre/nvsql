package ui

import (
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/grid"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/theme"
)

// connectionNews says more about the connection.
func connectionNews(state app.State) string {
	c := state.Connection
	problem := cleanLines(c.Problem) // a server or a command wrote it
	doing := connectionStage(state)
	doing = strings.ToUpper(doing[:min(len(doing), 1)]) + doing[min(len(doing), 1):] + ", ctrl+c stops"
	switch {
	case c.Status == app.FindingPassword, c.Status == app.Connecting:
		return doing
	case c.Status == app.Dropped && c.Attempt > 0:
		return problem + "\n" + doing
	case c.Status == app.Dropped:
		return problem + "\n" + keymap.First(app.Bindings(state), keymap.Refresh) + " connects again"
	}
	return problem
}

// drawSidebar shows the connections, or what is in the open one, with news about it
// below.
func drawSidebar(state app.State, width, height int) string {
	if len(state.Profiles) == 0 {
		return ansi.Wrap("No connections yet. Add one to "+state.ConfigPath+", see nvsql --example-config.", width, "")
	}
	var lines []string
	if app.HasHeading(app.Region{Height: height}) {
		lines = []string{heading(state, app.Sidebar, ansi.Truncate(sidebarTitle(state), width, "…"))}
	}
	news := newsLines(state.Connection, sidebarNews(state), width, (height-len(lines))/2)
	lines = append(lines, listLines(state, width, height-len(lines)-len(news))...)
	return strings.Join(append(lines, news...), "\n")
}

// sidebarTitle names what the list is of. The mark says that the connection isn't as
// it should be, or that its names are loading.
func sidebarTitle(state app.State) string {
	if app.ListsConnections(state) {
		return "Connections"
	}
	title := grid.Clean(state.Profiles[state.Connection.Profile].Name)
	if mark := connectionMark(state); mark != connectionMarks[app.Connected] {
		title += "  " + mark
	}
	return title
}

func connectionMark(state app.State) string {
	return loader(state, app.LoadingConnection, loader(state, app.LoadingNames, connectionMarks[state.Connection.Status]))
}

// listLines draws as many lines of the tree as fit, the selected one among them.
func listLines(state app.State, width, height int) []string {
	rows := app.Tree(state)
	height = max(height, 1)
	selected := app.SelectedRow(state, rows)
	// News below the list may leave less room than the core counted on.
	first := grid.ScrollRows(state.SidebarTop, selected, height, len(rows))
	last := min(first+height, len(rows))
	lines := make([]string, 0, last-first)
	for i := first; i < last; i++ {
		lines = append(lines, drawTreeRow(state, rows[i], i == selected && state.Focus == app.Sidebar, width))
	}
	return lines
}

func drawTreeRow(state app.State, row app.TreeRow, selected bool, width int) string {
	connection := app.ListsConnections(state)
	mark := " "
	switch {
	case connection && row.Node.Profile == state.Connection.Profile && state.Connection.Status != app.Disconnected:
		mark = connectionMark(state)
	case !connection && row.Node == state.Asked.Node:
		mark = loader(state, app.LoadingDefinition, mark)
	}
	text := strings.Repeat("  ", row.Depth) + mark + " " + grid.Clean(row.Label)
	detail := ""
	if row.Detail != "" {
		detail = "  " + grid.Clean(row.Detail)
	}
	if selected {
		return style(state.Theme, theme.Selection).Render(fit(ansi.Truncate(text+detail, width, "…"), width))
	}
	muted, main := style(state.Theme, theme.Muted), lipgloss.NewStyle()
	switch {
	case connection && mark != " ":
		main = main.Bold(true)
	case connection, row.Node.Name == "" && row.Node.Group != "":
		main = muted
	}
	text = ansi.Truncate(text, width, "…")
	detail = ansi.Truncate(detail, width-lipgloss.Width(text), "…")
	name := marked(text, places(text, app.Marked(state, app.Sidebar)), main, style(state.Theme, theme.Search))
	if detail == "" {
		return name
	}
	return name + muted.Render(detail)
}

// unverified is for a connection that is encrypted, but maybe to somebody else.
const unverified = "Server not verified"

// sidebarNews says more about what is going on.
func sidebarNews(state app.State) string {
	_, slow := app.Loader(state, app.LoadingNames)
	if slow && len(state.Schema.Tables)+len(state.Schema.Objects) == 0 {
		return "Loading the tables"
	}
	if news := connectionNews(state); news != "" {
		return news
	}
	var news []string
	if state.Schema.Partial {
		news = append(news, "Not all tables are listed: there are too many")
	}
	if c := state.Connection; c.Status == app.Connected && c.Unverified {
		news = append(news, unverified)
	}
	return strings.Join(news, "\n")
}

// newsLines describes the connection in at most height lines, starting with an
// empty one. A long problem is cut short rather than the password prompt.
func newsLines(c app.Connection, text string, width, height int) []string {
	var prompt []string
	if c.Status == app.AskingPassword {
		typed := utf8.RuneCountInString(c.Typed.Reveal())
		prompt = []string{"Password:", strings.Repeat("•", min(typed, width))}
	}
	var lines []string
	if text != "" {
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
