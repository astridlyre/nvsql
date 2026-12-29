// Package cli turns command-line arguments into a Command value. It decides
// what to do; cmd/nvsql does it.
package cli

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Command is what the user asked for on the command line.
//
//sumtype:decl
type Command interface{ isCommand() }

type (
	// StartTUI opens the interactive app.
	StartTUI struct{}
	// ShowVersion prints the version.
	ShowVersion struct{}
	// ShowUsage prints the usage text.
	ShowUsage struct{}
	// ShowManual prints the manual page.
	ShowManual struct{}
	// ShowExampleConfig prints a config file with every setting.
	ShowExampleConfig struct{}
	// ShowExampleTheme prints a theme file to start from.
	ShowExampleTheme struct{}
	// ShowExampleKeys prints all actions with their keys.
	ShowExampleKeys struct{}
	// SetPassword stores a connection's password in the keyring.
	SetPassword struct{ Connection string }
	// DeletePassword removes it from the keyring.
	DeletePassword struct{ Connection string }
	// PrintScript prints what makes a shell complete our command line.
	PrintScript struct{ Text string }
	// Suggest answers such a script: what fits as the last of these words?
	Suggest struct{ Words []string }
)

func (StartTUI) isCommand()          {}
func (ShowVersion) isCommand()       {}
func (ShowUsage) isCommand()         {}
func (ShowManual) isCommand()        {}
func (ShowExampleConfig) isCommand() {}
func (ShowExampleTheme) isCommand()  {}
func (ShowExampleKeys) isCommand()   {}
func (SetPassword) isCommand()       {}
func (DeletePassword) isCommand()    {}
func (PrintScript) isCommand()       {}
func (Suggest) isCommand()           {}

type option struct {
	names   []string
	help    string
	command Command
}

// options drives both parsing and the usage text. If several are given, the
// first one listed here wins.
var options = []option{
	{names: []string{"h", "help"}, help: "show this help", command: ShowUsage{}},
	{names: []string{"man"}, help: "print the manual page; to read it: nvsql --man | man -l -", command: ShowManual{}},
	{names: []string{"example-config"}, help: "print a config file with every setting", command: ShowExampleConfig{}},
	{names: []string{"example-keys"}, help: "print all keys you can change, for the config file", command: ShowExampleKeys{}},
	{names: []string{"example-theme"}, help: "print a theme file to start from", command: ShowExampleTheme{}},
	{names: []string{"version"}, help: "print the version", command: ShowVersion{}},
}

type command struct {
	words    string
	argument argument
	help     string
	build    func(argument string) Command
}

// argument is what a command needs, in the words of the usage text. They all
// need one.
type argument string

const (
	connection argument = "<connection>"
	shell      argument = "<shell>"
)

var commands = []command{
	{"password set", connection, "store a connection's password in your keyring", func(name string) Command { return SetPassword{name} }},
	{"password delete", connection, "remove it again", func(name string) Command { return DeletePassword{name} }},
	{"completion", shell, "print a script that completes in bash, zsh or fish", func(name string) Command { return PrintScript{scripts[name]} }},
}

// Parse maps arguments (without the program name) to a Command.
func Parse(args []string) (Command, error) {
	if len(args) > 0 && args[0] == asking {
		return Suggest{Words: args[1:]}, nil // also if they look like options
	}
	fs := flag.NewFlagSet("nvsql", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the caller reports errors

	chosen := make([]bool, len(options))
	for i, opt := range options {
		for _, name := range opt.names {
			fs.BoolVar(&chosen[i], name, false, opt.help)
		}
	}

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	for i, opt := range options {
		if chosen[i] {
			return opt.command, nil
		}
	}
	if fs.NArg() > 0 {
		return parseCommand(fs.Args())
	}
	return StartTUI{}, nil
}

// parseCommand never repeats more than the first word in an error, since a
// later one could be a password.
func parseCommand(args []string) (Command, error) {
	for _, c := range commands {
		words := strings.Fields(c.words)
		if len(args) < len(words) || !slices.Equal(args[:len(words)], words) {
			continue
		}
		switch rest := args[len(words):]; {
		case len(rest) == 0 || rest[0] == "":
			return nil, fmt.Errorf("%s needs a %s", c.words, c.argument)
		case len(rest) > 1 && c.argument == connection:
			return nil, fmt.Errorf("too many arguments for %s; it asks for the password itself", c.words)
		case len(rest) > 1:
			return nil, fmt.Errorf("too many arguments for %s", c.words)
		case c.argument == shell && scripts[rest[0]] == "":
			return nil, fmt.Errorf("%s works for bash, fish or zsh", c.words)
		default:
			return c.build(rest[0]), nil
		}
	}
	return nil, fmt.Errorf("unknown command %q", args[0])
}

// Entry is a command or an option, as people type it, with what it does.
type Entry struct{ Typed, Help string }

// Commands describes all commands.
func Commands() []Entry {
	list := make([]Entry, len(commands))
	for i, c := range commands {
		list[i] = Entry{c.words + " " + string(c.argument), c.help}
	}
	return list
}

// Options describes all options.
func Options() []Entry {
	list := make([]Entry, len(options))
	for i, opt := range options {
		list[i] = Entry{flagList(opt.names), opt.help}
	}
	return list
}

// Usage describes the command line. It has no trailing newline.
func Usage() string {
	lines := []string{"Usage: nvsql [options] [command]", "", "Without a command, nvsql opens its interface.", "", "Commands:"}
	for _, c := range Commands() {
		lines = append(lines, fmt.Sprintf("  %-29s  %s", c.Typed, c.Help))
	}
	lines = append(lines, "", "Options:")
	for _, opt := range Options() {
		lines = append(lines, fmt.Sprintf("  %-29s  %s", opt.Typed, opt.Help))
	}
	return strings.Join(lines, "\n")
}

func flagList(names []string) string {
	flags := make([]string, len(names))
	for i, name := range names {
		flags[i] = dashed(name)
	}
	return strings.Join(flags, ", ")
}

func dashed(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}
