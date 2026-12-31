package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"charm.land/lipgloss/v2"
	"golang.org/x/term"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/cli"
	"flat9.dev/nvsql/internal/clipboard"
	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/keymap"
	"flat9.dev/nvsql/internal/keyring"
	"flat9.dev/nvsql/internal/logfile"
	"flat9.dev/nvsql/internal/manual"
	"flat9.dev/nvsql/internal/mysql"
	"flat9.dev/nvsql/internal/postgres"
	"flat9.dev/nvsql/internal/sqlite"
	"flat9.dev/nvsql/internal/theme"
	"flat9.dev/nvsql/internal/tui"
)

var version = versionOf(debug.ReadBuildInfo())

// versionOf says which version was built. Go takes it from the git tag, so it is
// written down nowhere else.
func versionOf(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return info.Main.Version
}

// adapters lists the databases nvsql can talk to.
var adapters = []db.Adapter{mysql.Adapter{}, postgres.Adapter{}, sqlite.Adapter{}}

// world is everything run needs from outside, so that tests can replace it.
type world struct {
	getenv      func(string) string
	readFile    func(string) ([]byte, error)
	out         io.Writer
	passwords   passwordStore
	askPassword func(prompt string) (db.Secret, error)
	isDark      func() bool // the background of the terminal
	startTUI    func(state app.State, editor []string) error
}

type passwordStore interface {
	Set(connection string, password db.Secret) error
	Delete(connection string) error
}

func main() {
	err := run(os.Args[1:], world{
		getenv:      os.Getenv,
		readFile:    os.ReadFile,
		out:         os.Stdout,
		passwords:   keyring.Keyring{},
		askPassword: askPassword,
		// Without an answer it is taken to be dark, as most are.
		isDark:   func() bool { return lipgloss.HasDarkBackground(os.Stdin, os.Stdout) },
		startTUI: startTUI,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// run carries out the parsed command.
func run(args []string, w world) error {
	command, err := cli.Parse(args)
	if err != nil {
		_, _ = fmt.Fprintln(w.out, cli.Usage())
		return err
	}

	switch command := command.(type) {
	case cli.ShowVersion:
		_, err = fmt.Fprintln(w.out, "nvsql", version)
	case cli.ShowUsage:
		_, err = fmt.Fprintln(w.out, cli.Usage())
	case cli.ShowManual:
		var page string
		if page, err = manualPage(); err == nil {
			_, err = fmt.Fprint(w.out, page)
		}
	case cli.ShowExampleConfig:
		_, err = fmt.Fprint(w.out, config.Example)
	case cli.ShowExampleTheme:
		_, err = fmt.Fprint(w.out, theme.Example)
	case cli.ShowExampleKeys:
		_, err = fmt.Fprint(w.out, keymap.Example())
	case cli.PrintScript:
		_, err = fmt.Fprint(w.out, command.Text)
	case cli.Suggest:
		_, err = fmt.Fprint(w.out, cli.Lines(cli.Suggestions(command.Words, func() []cli.Suggestion { return connections(w) })))
	case cli.SetPassword:
		err = setPassword(command.Connection, w)
	case cli.DeletePassword:
		err = w.passwords.Delete(command.Connection)
	case cli.StartTUI:
		err = start(w)
	}
	return err
}

func start(w world) error {
	settings, path, err := loadConfig(w)
	if err != nil {
		return err
	}
	state := app.New(settings.Profiles...)
	state.ConfigPath, state.PromptForMutations, state.Keymap = path, settings.PromptForMutations, settings.Keymap
	if state.QueryDir, err = config.QueryDir(w.getenv); err != nil {
		return err
	}
	if state.SavedDir, err = config.SavedDir(w.getenv); err != nil {
		return err
	}
	if state.HistoryDir, err = config.HistoryDir(w.getenv); err != nil {
		return err
	}
	if state.Theme, err = chooseTheme(settings, path, w); err != nil {
		return err
	}
	return w.startTUI(state, settings.Editor.Command(w.getenv("HOME")))
}

// chooseTheme returns a built-in theme or the user's own. Without a choice, the
// terminal's background decides.
func chooseTheme(settings config.Config, configPath string, w world) (theme.Theme, error) {
	name := settings.Theme
	if name == "" || name == "auto" {
		name = "light"
		if w.isDark() {
			name = "dark"
		}
	}
	if t, ok := theme.BuiltIn(name); ok {
		return t, nil
	}
	return loadTheme(settings.ThemePath(configPath, w.getenv("HOME")), w)
}

func loadTheme(path string, w world) (theme.Theme, error) {
	text, err := w.readFile(path)
	if err != nil {
		return theme.Theme{}, fmt.Errorf("read theme %s: %w", path, err)
	}
	t, err := theme.Parse(text)
	if err != nil {
		return theme.Theme{}, fmt.Errorf("%s:\n%w", path, err)
	}
	return t, nil
}

// manualPage is the same for everyone, so it writes ~ for the home folder.
func manualPage() (string, error) {
	home := func(key string) string { return map[string]string{"HOME": "~"}[key] }
	var files []manual.File
	for _, file := range []struct {
		path func(func(string) string) (string, error)
		help string
	}{
		{config.Path, "the config file"},
		{config.QueryDir, "the queries in the editor, a file for each connection"},
		{config.SavedDir, "saved queries, a folder for each connection"},
		{config.HistoryDir, "the statements that ran, unless history = false"},
		{logfile.Path, "the log; it holds no statements and no passwords"},
	} {
		path, err := file.path(home)
		if err != nil {
			return "", err
		}
		files = append(files, manual.File{Path: path, Help: file.help})
	}
	return manual.Page(version, files), nil
}

// connections lists those in the config, for a shell. It has no place for a
// complaint about the config, so then there are none.
func connections(w world) []cli.Suggestion {
	settings, _, err := loadConfig(w)
	if err != nil {
		return nil
	}
	found := make([]cli.Suggestion, len(settings.Profiles))
	for i, profile := range settings.Profiles {
		found[i] = cli.Suggestion{Word: profile.Name, Help: profile.Adapter}
	}
	return found
}

func setPassword(connection string, w world) error {
	settings, _, err := loadConfig(w)
	if err != nil {
		return err
	}
	var names []string
	known := false
	for _, profile := range settings.Profiles {
		names = append(names, profile.Name)
		known = known || profile.Name == connection
	}
	if !known {
		return fmt.Errorf("no connection %q in the config, only: %s", connection, strings.Join(names, ", "))
	}

	password, err := w.askPassword(fmt.Sprintf("Password for %s: ", connection))
	if err != nil {
		return fmt.Errorf("read password: %w", err)
	}
	if password.Reveal() == "" {
		return errors.New("no password given")
	}
	if err := w.passwords.Set(connection, password); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w.out, "Stored the password for %s.\n", connection)
	return err
}

// loadConfig reads the config file. A missing one is the same as an empty one.
func loadConfig(w world) (config.Config, string, error) {
	path, err := config.Path(w.getenv)
	if err != nil {
		return config.Config{}, "", err
	}
	text, err := w.readFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return config.Config{}, path, err
	}
	descriptions := make([]db.Description, len(adapters))
	for i, adapter := range adapters {
		descriptions[i] = adapter.Describe()
	}
	settings, err := config.Parse(text, descriptions)
	if err != nil {
		return config.Config{}, path, fmt.Errorf("%s:\n%w", path, err)
	}
	return settings, path, nil
}

// askPassword reads a password without showing it, or a line from a pipe.
func askPassword(prompt string) (db.Secret, error) {
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return db.Secret{}, err
		}
		return db.NewSecret(strings.TrimRight(line, "\r\n")), nil
	}
	fmt.Fprint(os.Stderr, prompt)
	text, err := term.ReadPassword(stdin)
	fmt.Fprintln(os.Stderr)
	return db.NewSecret(string(text)), err
}

func startTUI(state app.State, editor []string) error {
	logger, closer, err := openLog()
	if err != nil {
		// Logging is not worth refusing to start over.
		fmt.Fprintf(os.Stderr, "Warning: not logging: %v\n", err)
		logger, closer = slog.New(slog.DiscardHandler), io.NopCloser(nil)
	}
	defer func() { _ = closer.Close() }() // the last thing we do, so there is nobody to tell

	logger.Info("started", "version", version)
	settings := tui.Config{Logger: logger, Editor: editor, Adapters: adapters, Passwords: keyring.Keyring{}}
	if tool := clipboard.Find(os.Getenv, exec.LookPath); tool != nil {
		settings.Clipboard = tool
	}
	// Closing the terminal window has to end the setup commands too. That takes a moment, and
	// a ctrl+c must not cut it short.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	err = tui.Run(ctx, state, settings)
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
