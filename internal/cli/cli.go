// Package cli turns command-line arguments into a Command value. It decides
// what to do; cmd/nvsql does it.
package cli

import (
	"flag"
	"fmt"
	"io"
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
)

func (StartTUI) isCommand()    {}
func (ShowVersion) isCommand() {}
func (ShowUsage) isCommand()   {}

type option struct {
	names   []string
	help    string
	command Command
}

// options drives both parsing and the usage text. If several are given, the
// first one listed here wins.
var options = []option{
	{names: []string{"h", "help"}, help: "show this help", command: ShowUsage{}},
	{names: []string{"version"}, help: "print the version", command: ShowVersion{}},
}

// Parse maps arguments (without the program name) to a Command.
func Parse(args []string) (Command, error) {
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
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	for i, opt := range options {
		if chosen[i] {
			return opt.command, nil
		}
	}
	return StartTUI{}, nil
}

// Usage describes the command line. It has no trailing newline.
func Usage() string {
	lines := []string{"Usage: nvsql [options]", "", "Options:"}
	for _, opt := range options {
		lines = append(lines, fmt.Sprintf("  %-12s  %s", flagList(opt.names), opt.help))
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
