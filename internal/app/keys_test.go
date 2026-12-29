package app

import "testing"

// The page covers everything, so no key may reach what is behind it.
func TestAllKeysPage(t *testing.T) {
	for _, start := range []string{"", "ctrl+w j", "ctrl+w h"} {
		before, _ := play(connected(), keys(start))
		if start == "" {
			before = connected()
		}
		open, effects := play(before, keys("ctrl+w ?"))
		if !open.Keys || effects != nil {
			t.Fatalf("after %q: not open, %#v", start, effects)
		}
		still, effects := play(open, []Event{Pasted{Text: "drop table x"}})
		if effects != nil || !still.Keys {
			t.Errorf("a paste went through: %#v", effects)
		}
		for _, key := range []string{"esc", "x", "ctrl+w", "ctrl+q", "enter"} {
			closed, effects := play(open, []Event{KeyPressed{Key: key, Text: key}})
			if closed.Keys || effects != nil || closed.PendingKeys != "" || closed.Focus != before.Focus {
				t.Errorf("%s: %#v, focus %s, pending %q", key, effects, closed.Focus, closed.PendingKeys)
			}
		}
	}
}

// In insert mode these keys are text.
func TestKeysPageLeavesTypingAlone(t *testing.T) {
	state, _ := play(connected(), []Event{mode("insert")})
	if state, _ = play(state, keys("ctrl+w ?")); state.Keys {
		t.Error("opened while typing")
	}
}

// Content never overlaps the lines between panes, and SQL lines up with the
// results below it.
func TestInside(t *testing.T) {
	for width := 1; width <= 130; width += 3 {
		for height := 2; height <= 45; height++ {
			for _, state := range allStates(width, height) {
				for _, r := range Layout(state) {
					in := r.Inside()
					if in.Width < 0 || in.Height < 0 || in.X < r.X || in.Y < r.Y {
						t.Fatalf("%+v inside %+v", in, r)
					}
					if in.Width > 0 && in.X+in.Width > r.X+r.Width || in.Height > 0 && in.Y+in.Height > r.Y+r.Height {
						t.Fatalf("%+v reaches out of %+v", in, r)
					}
				}
			}
		}
	}
	at := map[Pane]Region{}
	outer := map[Pane]Region{}
	for _, r := range Layout(State{Width: 100, Height: 30, Focus: Query}) {
		at[r.Pane], outer[r.Pane] = r.Inside(), r
	}
	if at[Query].X != at[Results].X+1 { // cells have a space on either side
		t.Errorf("query at %d, results at %d", at[Query].X, at[Results].X)
	}
	if at[Results].Y != outer[Results].Y+1 || at[Sidebar].X+at[Sidebar].Width >= outer[Query].X {
		t.Errorf("no room for the lines: %+v", at)
	}
}
