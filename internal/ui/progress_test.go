package ui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"flat9.dev/nvsql/internal/app"
)

func TestExportProgressIsDrawn(t *testing.T) {
	heading := func(rows, total, width int) string {
		state := treeState()
		state.Run = app.Run{ID: 1, Status: app.Succeeded, Result: people, Total: 5000}
		state.Exporting = app.Exporting{ID: 1, Active: true, Rows: rows, Total: total}
		state.Waits = map[app.Load]app.Wait{app.LoadingExport: {ID: 1, Ticks: 5}}
		return ansi.Strip(resultsHeading(state, width))
	}
	for _, tt := range []struct {
		rows, total, width int
		want               string
	}{
		{0, 5000, 100, "exporting ░░░░░░░░░░ 0%, ctrl+c cancels"},
		{1, 5000, 100, "exporting ░░░░░░░░░░ 0%, ctrl+c cancels"},
		{2250, 5000, 100, "exporting ████░░░░░░ 45%, ctrl+c cancels"},
		{4999, 5000, 100, "exporting █████████░ 99%, ctrl+c cancels"}, // not done, so not 100
		{5000, 5000, 100, "exporting ██████████ 100%, ctrl+c cancels"},
		{0, 0, 100, "exporting, ctrl+c cancels"}, // the database still thinks
		{1, 0, 100, "exporting, 1 row so far, ctrl+c cancels"},
		{12000, 0, 100, "exporting, 12,000 rows so far, ctrl+c cancels"},
		{5001, 5000, 100, "exporting, 5,001 rows so far, ctrl+c cancels"},
		// With less room the bar goes first, then what the query did. How far the
		// export is stays longest.
		{2250, 5000, 66, "ms  ⠸ exporting 45%, ctrl+c cancels"},
		{2250, 5000, 56, "  ⠸ exporting ████░░░░░░ 45%, ctrl+c cancels"},
		{12000, 0, 56, "  ⠸ exporting, 12,000 rows so far, ctrl+c cancels"},
		{2250, 5000, 40, "  ⠸ exporting 45%, ctrl+c cancels"},
		{2250, 5000, 25, "  ⠸ exporting 45%"},
	} {
		got := heading(tt.rows, tt.total, tt.width)
		if !strings.Contains(got, tt.want) || tt.width < 60 && !strings.HasPrefix(got, tt.want) {
			t.Errorf("%d of %d in %d: %q, want %q", tt.rows, tt.total, tt.width, got, tt.want)
		}
	}
	for width := 1; width < 120; width++ {
		if got := heading(1<<40, 1<<41, width); lipgloss.Width(got) > width {
			t.Fatalf("%d wide in %d: %q", lipgloss.Width(got), width, got)
		}
	}
}
