package ui

import (
	"strings"
	"unicode/utf8"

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

// connectionNews says more about the connection.
func connectionNews(state app.State) string {
	c := state.Connection
	problem := cleanLines(c.Problem) // a server or a command wrote it
	switch {
	case c.Status == app.FindingPassword:
		return "Asking the keyring"
	case c.Status == app.Connecting && c.Profile < len(state.Profiles) && state.Profiles[c.Profile].Setup.Command != "":
		return "Running the setup command, ctrl+c stops"
	case c.Status == app.Connecting && c.Reopening:
		return "Reconnecting, ctrl+c stops"
	case c.Status == app.Connecting:
		return "Connecting, ctrl+c stops"
	case c.Status == app.Dropped && c.Attempt > 0:
		return problem + "\nTrying again soon, ctrl+c stops"
	}
	return problem
}

// drawSidebar shows the connections and what is open below them, with news about the current one below.
func drawSidebar(state app.State, width, height int) string {
	if len(state.Profiles) == 0 {
		return ansi.Wrap("No connections yet. Add one to "+state.ConfigPath+", see nvsql --example-config.", width, "")
	}
	var lines []string
	if app.HasHeading(app.Region{Height: height}) {
		lines = []string{heading(state, app.Sidebar, "Connections")}
	}
	news := newsLines(state.Connection, sidebarNews(state), width, (height-len(lines))/2)
	lines = append(lines, listLines(state, width, height-len(lines)-len(news))...)
	return strings.Join(append(lines, news...), "\n")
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
	mark := " "
	if row.Depth == 0 && row.Node.Profile == state.Connection.Profile && state.Connection.Status != app.Disconnected {
		mark = connectionMarks[state.Connection.Status]
		mark = loader(state, app.LoadingConnection, loader(state, app.LoadingNames, mark))
	}
	text := mark + " " + strings.Repeat("  ", row.Depth) + grid.Clean(row.Label)
	if row.Depth > 0 && row.Node == state.Asked.Node { // the picture takes some of the space before the name
		text = strings.Repeat("  ", row.Depth) + loader(state, app.LoadingDefinition, " ") + " " + grid.Clean(row.Label)
	}
	detail := ""
	if row.Detail != "" {
		detail = "  " + grid.Clean(row.Detail)
	}
	if selected {
		return style(state.Theme, theme.Selection).Render(fit(ansi.Truncate(text+detail, width, "…"), width))
	}
	muted, main := style(state.Theme, theme.Muted), lipgloss.NewStyle()
	switch {
	case mark != " ":
		main = main.Bold(true)
	case row.Depth == 0, row.Node.Name == "" && row.Node.Group != "":
		main = muted
	}
	text = ansi.Truncate(text, width, "…")
	detail = ansi.Truncate(detail, width-lipgloss.Width(text), "…")
	name := marked(text, app.Marked(state, app.Sidebar), main, style(state.Theme, theme.Search))
	if detail == "" {
		return name
	}
	return name + muted.Render(detail)
}

// sidebarNews says more about what is going on.
func sidebarNews(state app.State) string {
	_, slow := app.Loader(state, app.LoadingNames)
	if slow && len(state.Schema.Tables)+len(state.Schema.Objects) == 0 {
		return "Loading the tables"
	}
	if news := connectionNews(state); news != "" || !state.Schema.Partial {
		return news
	}
	return "Not all tables are listed: there are too many"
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
