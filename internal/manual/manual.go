// Package manual writes the manual page.
package manual

import (
	"fmt"
	"strings"

	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/keymap"
)

// File is something nvsql keeps, with what it is for.
type File struct{ Path, Help string }

const about = `nvsql is a terminal interface for databases, with Neovim as its editor. It runs
queries, shows what a database contains, explains how statements run, and copies or
exports results. It works with MySQL 8 or later, PostgreSQL 15 or later and
SQLite, and needs Neovim 0.12 or later.

Without a command, nvsql opens its interface. Choose a connection in the sidebar,
write a statement, and press enter on it to run it.`

// startups are the lines that turn completion on.
const startups = `~/.bashrc                    source <(nvsql completion bash)
~/.zshrc                     source <(nvsql completion zsh)
~/.config/fish/config.fish   nvsql completion fish | source`

const aboutKeys = `In the query pane all of Neovim's own keys work, too. The status line shows the most
useful keys, and ctrl+w ? shows all of them. Keys with a space in between are pressed
one after the other. The keys of nvsql can be changed in the config file:
nvsql --example-keys prints them all.`

const aboutConfig = `Connections and settings are in one file. Passwords never are: they go into the
keyring of your system, or nvsql asks for them. This is what nvsql --example-config
prints, with every setting:`

const aboutExit = `0 if all went well, and 1 after an error.`

// variables change where the files are.
var variables = []File{
	{"XDG_CONFIG_HOME", "the folder to use instead of ~/.config, if it is an absolute path"},
	{"XDG_DATA_HOME", "the same for ~/.local/share"},
	{"XDG_STATE_HOME", "the same for ~/.local/state"},
}

const website = "https://github.com/astridlyre/nvsql"

// Page is the manual page, in the language of man(7).
func Page(version string, files []File) string {
	var p page
	p.request(".TH", "NVSQL", "1", "", "nvsql "+version, "User Commands")
	p.request(".nh") // a hyphen in a path or an address would be wrong
	p.request(".SH", "NAME")
	p.WriteString("nvsql \\- terminal interface for databases, with Neovim as its editor\n")
	p.request(".SH", "SYNOPSIS")
	p.text("nvsql [options] [command]")
	p.request(".SH", "DESCRIPTION")
	p.text(about)
	p.request(".SH", "COMMANDS")
	for _, entry := range cli.Commands() {
		p.item(entry.Typed, entry.Help)
	}
	p.request(".PP")
	p.text("The script goes into the startup file of the shell. For zsh, put it after compinit.")
	p.asItIs(startups)
	p.request(".SH", "OPTIONS")
	for _, entry := range cli.Options() {
		p.item(entry.Typed, entry.Help)
	}
	p.request(".SH", "KEYS")
	p.text(aboutKeys)
	for _, section := range keymap.Guide(keymap.Default) {
		p.request(".SS", section.Title)
		p.request(".PD", "0") // no empty lines between them
		for _, entry := range section.Entries {
			p.item(entry.Keys, entry.Help)
		}
		p.request(".PD")
	}
	p.request(".SH", "CONFIGURATION")
	p.text(aboutConfig)
	p.asItIs(config.Example)
	p.request(".SH", "FILES")
	for _, file := range files {
		p.item(file.Path, file.Help)
	}
	p.request(".SH", "ENVIRONMENT")
	for _, variable := range variables {
		p.item(variable.Path, variable.Help)
	}
	p.request(".SH", "EXIT STATUS")
	p.text(aboutExit)
	p.request(".SH", "SEE ALSO")
	p.text("nvim(1)\n\nTunnels, themes and your own Neovim config: " + website)
	return p.String()
}

// page is a text in the language of man(7). A line of it that starts with a dot
// is a request, and any other is text.
type page struct{ strings.Builder }

func (p *page) request(name string, arguments ...string) {
	p.WriteString(name)
	for _, argument := range arguments {
		argument = escape(argument)
		if argument == "" || strings.Contains(argument, " ") {
			argument = `"` + argument + `"`
		}
		fmt.Fprintf(&p.Builder, " %s", argument)
	}
	p.WriteString("\n")
}

// text writes paragraphs, with an empty line between them.
func (p *page) text(text string) {
	for i, paragraph := range strings.Split(text, "\n\n") {
		if i > 0 {
			p.request(".PP")
		}
		p.lines(paragraph)
	}
}

func (p *page) lines(text string) {
	for line := range strings.SplitSeq(text, "\n") {
		fmt.Fprintf(&p.Builder, "\\&%s\n", escape(line)) // \& is nothing, but no request starts with it
	}
}

// item is a term, in bold, with a text next to it or below.
func (p *page) item(term, help string) {
	p.request(".TP", "16")
	p.request(".B", term)
	p.lines(help)
}

// asItIs keeps the lines and the spaces.
func (p *page) asItIs(text string) {
	p.request(".PP")
	p.request(".nf")
	p.lines(strings.TrimSuffix(text, "\n"))
	p.request(".fi")
}

// escape writes signs so that they arrive as they are. Without it some become
// typographic, so that one could not copy them, and others are commands.
func escape(text string) string { return escapes.Replace(text) }

var escapes = strings.NewReplacer(
	`\`, `\e`, `-`, `\-`, `'`, `\(aq`, `"`, `\(dq`, "`", `\(ga`, `^`, `\(ha`, `~`, `\(ti`,
)
