package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/tui"
)

const version = "dev"

func main() {
	startTUI := func(state app.State) error {
		return tui.Run(context.Background(), state)
	}
	if err := run(os.Args[1:], os.Stdout, startTUI); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// run carries out the parsed command. startTUI is a parameter so tests don't
// need a terminal.
func run(args []string, out io.Writer, startTUI func(app.State) error) error {
	command, err := cli.Parse(args)
	if err != nil {
		_, _ = fmt.Fprintln(out, cli.Usage())
		return err
	}

	switch command.(type) {
	case cli.ShowVersion:
		_, err = fmt.Fprintln(out, "nvsql", version)
	case cli.ShowUsage:
		_, err = fmt.Fprintln(out, cli.Usage())
	case cli.StartTUI:
		err = startTUI(app.State{Version: version, Usage: cli.Usage()})
	}
	return err
}
