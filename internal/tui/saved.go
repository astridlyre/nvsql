package tui

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/files"
)

// longestQuery is the most of a saved query that we read. A bigger file is there
// by mistake.
const longestQuery = 1 << 20

func loadQueries(effect app.LoadQueries) tea.Cmd {
	return func() tea.Msg {
		texts, err := files.Texts(effect.Folder, app.SavedEnding, longestQuery)
		if err != nil {
			return app.QueriesLoaded{ID: effect.ID, Problem: err.Error()}
		}
		queries := make([]app.SavedQuery, len(texts))
		for i, text := range texts {
			queries[i] = app.SavedQuery{Name: strings.TrimSuffix(text.Name, app.SavedEnding), Text: text.Text, Changed: text.Changed}
			if text.Err != nil {
				queries[i].Problem = text.Err.Error()
			}
		}
		return app.QueriesLoaded{ID: effect.ID, Now: time.Now(), Queries: queries}
	}
}

// makeOurs creates one of our own folders, which only the user can look into.
func makeOurs(folder string) error { return os.MkdirAll(folder, 0o700) }

func saveQuery(effect app.SaveQuery) tea.Cmd {
	return func() tea.Msg {
		err := writeText(effect)
		if errors.Is(err, fs.ErrExist) {
			err = errors.New("another query has that name by now")
		}
		if err != nil {
			return app.QuerySaved{Name: effect.Name, Problem: err.Error()}
		}
		return app.QuerySaved{Name: effect.Name}
	}
}

func writeText(effect app.SaveQuery) error {
	if err := makeOurs(filepath.Dir(effect.Path)); err != nil {
		return err
	}
	file, err := files.Create(effect.Path, effect.Replace)
	if err != nil {
		return err
	}
	defer file.Abort()
	if err := file.WriteString(effect.Text); err != nil {
		return err
	}
	return file.Commit()
}

func deleteQuery(effect app.DeleteQuery) tea.Cmd {
	return func() tea.Msg {
		if err := files.Remove(effect.Path); err != nil {
			return app.QueryDeleted{Name: effect.Name, Problem: err.Error()}
		}
		return app.QueryDeleted{Name: effect.Name}
	}
}
