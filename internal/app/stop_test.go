package app

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// A message says that ctrl+c stops what is in the way, so it has to, wherever one reads it.
func TestCtrlCStopsWhatIsInTheWay(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*State)
		want   Effect
	}{
		"a query":   {func(s *State) { s.Run = Run{ID: 7, Status: Running, Statement: "select 1"} }, CancelQuery{ID: 7}},
		"a plan":    {func(s *State) { s.Planning = Planning{ID: 7, Active: true, Connection: s.Connection.ID} }, CancelExplain{ID: 7}},
		"an export": {func(s *State) { s.Exporting = Exporting{ID: 7, Active: true, Connection: s.Connection.ID} }, CancelExport{ID: 7}},
		"a trace":   {func(s *State) { s.Tracing = Tracing{ID: 7, Active: true, Connection: s.Connection.ID} }, CancelTrace{ID: 7}},
	} {
		busy := browsing()
		tt.change(&busy)
		if occupied(busy) == "" {
			t.Fatalf("%s keeps nobody waiting", name)
		}
		for _, way := range []string{"", "j", "-", "ctrl+w l", "ctrl+w l ctrl+w j"} {
			state, _ := play(busy, keys(way))
			state, effects := play(state, keys("ctrl+c"))
			if !slices.ContainsFunc(effects, func(e Effect) bool { return reflect.DeepEqual(e, tt.want) }) {
				t.Errorf("%s, after %q in %s: %s", name, way, KeyContext(state), fmt.Sprintf("%#v", effects))
			}
		}
	}
	// There may be a row for each in uses, and one that can't be stopped would be a trap.
	for i, use := range uses(browsing()) {
		if use.stop == nil {
			t.Errorf("no way to stop number %d: %s", i, use.says)
		}
	}
}
