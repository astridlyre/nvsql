package ui

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/app"
	"flat9.dev/nvsql/internal/keymap"
)

func TestOtherKeysAreShown(t *testing.T) {
	changed, problems := keymap.Change(keymap.Default, map[string][]string{"copy value": {"Y"}, "export JSON": {"x j"}, "export CSV": {"x v"}, "refresh": {"f5"}, "show whole row": {"f6"}, "disconnect": {"f7"}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	results := treeState()
	results.Width, results.Height, results.Focus = 120, 40, app.Results
	pending := results
	pending.PendingKeys = "x"
	page := results
	page.Keys = true
	empty := results
	empty.Run.Result.Rows = nil
	dropped := results
	dropped.Connection.Status, dropped.Connection.Problem, dropped.Focus = app.Dropped, "gone", app.Sidebar

	for name, tt := range map[string]struct {
		state    app.State
		old, new []string
	}{
		"hints":      {results, []string{"y copy", "e export", "enter whole row"}, []string{"Y copy value", "x export", "f6 whole row"}},
		"no rows":    {empty, nil, nil},
		"unfinished": {pending, nil, []string{"j v JSON, CSV"}},
		"all keys":   {page, []string{"y c  ", "ctrl+l", "e j/v"}, []string{"Y ", "f5", "x j/v", "f7", "ctrl+w ?", "ctrl+c"}},
		"dropped":    {dropped, []string{"ctrl+l connects again"}, []string{"f5 connects again"}},
	} {
		before := plain(Render(tt.state))
		tt.state.Keymap = changed
		after := plain(Render(tt.state))
		for _, old := range tt.old {
			if !strings.Contains(before, old) || strings.Contains(after, old) {
				t.Errorf("%s: %q before and not after:\n%s\n%s", name, old, before, after)
			}
		}
		for _, want := range tt.new {
			if !strings.Contains(after, want) {
				t.Errorf("%s: no %q in:\n%s", name, want, after)
			}
		}
	}
}
