package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	err := run(os.Args[1:], os.Stdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("nvsql", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // Suppress default error output

	fs.Usage = func() {
		_, _ = fmt.Fprintln(out, "Usage: nvsql [options]")
	}

	version := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if *version {
		_, _ = fmt.Fprintln(out, "nvsql dev")
		return nil
	}

	fs.Usage()
	return nil
}
