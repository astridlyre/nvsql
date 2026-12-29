package app

import (
	"slices"
	"testing"
)

// allStates returns every combination of the fields Layout depends on, at one
// size. It includes states the keys can't reach.
func allStates(width, height int) []State {
	var states []State
	flags := []bool{false, true}
	for _, focus := range []Pane{Sidebar, Query, Results} {
		for _, zoomed := range flags {
			for _, sidebarHidden := range flags {
				for _, resultsHidden := range flags {
					states = append(states, State{
						Width: width, Height: height, Focus: focus, Zoomed: zoomed,
						SidebarHidden: sidebarHidden, ResultsHidden: resultsHidden,
					})
				}
			}
		}
	}
	return states
}

// Whatever the size and state, each cell above the status bar belongs to
// exactly one pane, and the focused pane is visible.
func TestLayoutFillsTheScreen(t *testing.T) {
	for width := 1; width <= 130; width++ {
		for height := 2; height <= 45; height++ {
			for _, state := range allStates(width, height) {
				checkFills(t, state)
				if t.Failed() {
					return // one broken state is enough to read
				}
			}
		}
	}
}

func checkFills(t *testing.T, state State) {
	t.Helper()
	bodyHeight := state.Height - StatusHeight
	covered := make([]int, state.Width*bodyHeight)
	regions := Layout(state)

	for _, r := range regions {
		if r.Width < 1 || r.Height < 1 || r.X < 0 || r.Y < 0 || r.X+r.Width > state.Width || r.Y+r.Height > bodyHeight {
			t.Errorf("%+v is empty or off screen in %+v", r, state)
			return
		}
		for y := r.Y; y < r.Y+r.Height; y++ {
			for x := r.X; x < r.X+r.Width; x++ {
				covered[y*state.Width+x]++
			}
		}
	}
	if i := slices.IndexFunc(covered, func(n int) bool { return n != 1 }); i >= 0 {
		t.Errorf("cell x=%d y=%d is covered %d times in %+v: %+v", i%state.Width, i/state.Width, covered[i], state, regions)
	}
	if !slices.Contains(visible(regions), state.Focus) {
		t.Errorf("focused pane is not visible in %+v: %+v", state, regions)
	}
}

func TestLayoutChoosesPanes(t *testing.T) {
	tests := []struct {
		name  string
		state State
		want  []Pane
	}{
		{name: "everything", state: State{Width: 120, Height: 40, Focus: Query}, want: []Pane{Sidebar, Query, Results}},
		{name: "hidden panes", state: State{Width: 120, Height: 40, Focus: Query, SidebarHidden: true, ResultsHidden: true}, want: []Pane{Query}},
		{name: "a classic 80x24 terminal fits everything", state: State{Width: 80, Height: 24, Focus: Query}, want: []Pane{Sidebar, Query, Results}},
		{name: "narrow drops the sidebar first", state: State{Width: 50, Height: 40, Focus: Query}, want: []Pane{Query, Results}},
		{name: "narrow with the sidebar focused", state: State{Width: 50, Height: 40, Focus: Sidebar}, want: []Pane{Sidebar}},
		{name: "short drops the drawer", state: State{Width: 120, Height: 8, Focus: Query}, want: []Pane{Sidebar, Query}},
		{name: "short with the drawer focused", state: State{Width: 120, Height: 8, Focus: Results}, want: []Pane{Sidebar, Results}},
		{name: "zoomed", state: State{Width: 120, Height: 40, Focus: Results, Zoomed: true}, want: []Pane{Results}},
		{name: "size unknown", state: State{Focus: Query}},
		{name: "room only for the status bar", state: State{Width: 80, Height: 1, Focus: Query}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := visible(Layout(tt.state)); !slices.Equal(got, tt.want) {
				t.Errorf("visible panes = %v, want %v", got, tt.want)
			}
		})
	}
}

// The query pane is where the work happens, so it gets the most room.
func TestLayoutFavoursTheQueryPane(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {300, 90}} {
		area := map[Pane]int{}
		for _, r := range Layout(State{Width: size[0], Height: size[1], Focus: Query}) {
			area[r.Pane] = r.Width * r.Height
		}
		if area[Query] == 0 || area[Query] <= area[Sidebar] || area[Query] <= area[Results] {
			t.Errorf("at %v areas are %v, want query largest", size, area)
		}
	}
}

func visible(regions []Region) []Pane {
	var panes []Pane
	for _, r := range regions {
		panes = append(panes, r.Pane)
	}
	return panes
}
