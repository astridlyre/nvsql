package tui

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/export"
	"flat9.dev/nvsql/internal/files"
)

func listFolders(effect app.ListFolders) tea.Cmd {
	return func() tea.Msg {
		path, err := files.Resolve(effect.Path)
		if err != nil {
			return app.FoldersListed{ID: effect.ID, Problem: err.Error()}
		}
		names, err := files.Folders(path)
		if err != nil {
			return app.FoldersListed{ID: effect.ID, Problem: err.Error()}
		}
		return app.FoldersListed{ID: effect.ID, Names: names}
	}
}

func checkFile(effect app.CheckFile) tea.Cmd {
	return func() tea.Msg {
		path, err := files.Resolve(effect.Path)
		if err != nil {
			return app.FileChecked{ID: effect.ID, Problem: err.Error()}
		}
		if effect.Private {
			if err := makeOurs(filepath.Dir(path)); err != nil {
				return app.FileChecked{ID: effect.ID, Problem: err.Error()}
			}
		}
		exists, err := files.Check(path)
		if err != nil {
			return app.FileChecked{ID: effect.ID, Problem: err.Error()}
		}
		return app.FileChecked{ID: effect.ID, Exists: exists}
	}
}

// export never logs where the file is, nor an error that might quote the
// statement.
func (s *shell) export(effect app.Export) tea.Cmd {
	rows := stored(effect.Result)
	if effect.Statement != "" {
		streamer, ok := s.sessions[effect.Connection].(db.Streamer)
		if !ok {
			return func() tea.Msg {
				return app.ExportFailed{ID: effect.ID, Problem: "This connection can't read all rows."}
			}
		}
		rows = func(ctx context.Context, sink db.Sink) error { return streamer.Stream(ctx, effect.Statement, sink) }
	}
	ctx, wait, end := s.begin(exports, effect.ID, effect.Connection)
	return func() tea.Msg {
		defer end()
		wait()
		begin := time.Now()
		path, written, err := writeRows(ctx, effect, rows)
		s.config.Logger.Info("export ended", "took", time.Since(begin), "rows", written, "failed", err != nil)
		if err == nil {
			return app.ExportFinished{ID: effect.ID, Rows: written, Path: path}
		}
		problem := err.Error()
		if errors.Is(err, fs.ErrExist) {
			problem = "Another file has that name by now."
		}
		return app.ExportFailed{
			ID: effect.ID, Problem: problem,
			Cancelled: errors.Is(err, context.Canceled), ConnectionLost: errors.Is(err, db.ErrSessionLost),
		}
	}
}

// stored hands over rows that we have, like a db.Streamer does.
func stored(result db.Result) func(context.Context, db.Sink) error {
	return func(_ context.Context, sink db.Sink) error {
		if err := sink.Columns(result.Columns); err != nil {
			return err
		}
		for _, row := range result.Rows {
			if err := sink.Row(row); err != nil {
				return err
			}
		}
		return nil
	}
}

// writeRows writes the file as the rows come in. Unless all goes well, there is
// no file in the end.
func writeRows(ctx context.Context, effect app.Export, rows func(context.Context, db.Sink) error) (path string, written int, err error) {
	path, err = files.Resolve(effect.Path)
	if err != nil {
		return "", 0, err
	}
	file, err := files.Create(path, effect.Replace)
	if err != nil {
		return "", 0, err
	}
	defer file.Abort()

	var layout export.Layout
	before := ""
	err = rows(ctx, db.Sink{
		Columns: func(names []string) error {
			layout = export.Layouts[effect.Format](names)
			before = layout.First
			return file.WriteString(layout.Head)
		},
		Row: func(values []db.Value) error {
			if err := ctx.Err(); err != nil { // many rows may still be on their way
				return err
			}
			line := before + layout.Row(values)
			before = layout.Between
			written++
			return file.WriteString(line)
		},
	})
	if err != nil {
		return "", written, err
	}
	if err := file.WriteString(layout.Tail); err != nil {
		return "", written, err
	}
	return path, written, file.Commit()
}
