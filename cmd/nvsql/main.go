package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/logfile"
	"flat9.dev/nvsql/internal/tui"
)

const version = "dev"

// editorCommand runs without the user's own Neovim config until nvsql has a
// config file to choose one.
var editorCommand = []string{"nvim", "--embed", "--clean"}

func main() {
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
		err = startTUI(app.New())
	}
	return err
}

func startTUI(state app.State) error {
	logger, closer, err := openLog()
	if err != nil {
		// Logging is not worth refusing to start over.
		fmt.Fprintf(os.Stderr, "Warning: not logging: %v\n", err)
		logger, closer = slog.New(slog.DiscardHandler), io.NopCloser(nil)
	}
	defer func() { _ = closer.Close() }()

	logger.Info("started", "version", version)
	err = tui.Run(context.Background(), state, tui.Config{Logger: logger, Editor: editorCommand})
	logger.Info("stopped", "error", err)
	return err
}

func openLog() (*slog.Logger, io.Closer, error) {
	path, err := logfile.Path(os.Getenv)
	if err != nil {
		return nil, nil, err
	}
	return logfile.Open(path)
}
