package app

// Region is the part of the screen a pane covers, in cells, borders included.
type Region struct {
	Pane                Pane
	X, Y, Width, Height int
}

// Inside returns the part of the region within its border.
func (r Region) Inside() Region {
	r.X, r.Y = r.X+1, r.Y+1
	r.Width, r.Height = max(r.Width-2, 0), max(r.Height-2, 0)
	return r
}

// StatusHeight is the number of rows kept for the status bar at the bottom.
const StatusHeight = 1

const (
	// Below these sizes there is only room for one side of a split.
	minWidthForSidebar = 60
	minHeightForDrawer = 10

	minSidebarWidth = 20
	maxSidebarWidth = 40
)

// HeaderHeight is the number of rows the column names take in the results.
const HeaderHeight = 1

// insideOf returns the space within a pane's frame, if the pane is in sight.
func insideOf(state State, pane Pane) (Region, bool) {
	for _, region := range Layout(state) {
		if region.Pane == pane {
			return region.Inside(), true
		}
	}
	return Region{}, false
}

// Layout says where each visible pane goes. The regions fill the screen above
// the status bar exactly, and the focused pane is always among them.
func Layout(state State) []Region {
	body := Region{Pane: state.Focus, Width: state.Width, Height: state.Height - StatusHeight}
	if body.Width < 1 || body.Height < 1 {
		return nil
	}
	narrow := body.Width < minWidthForSidebar
	if state.Zoomed || (narrow && state.Focus == Sidebar) {
		return []Region{body}
	}
	if narrow || (state.SidebarHidden && state.Focus != Sidebar) {
		return stack(state, body)
	}

	sidebar, rest := body, body
	sidebar.Pane = Sidebar
	sidebar.Width = min(max(body.Width/4, minSidebarWidth), maxSidebarWidth)
	rest.X += sidebar.Width
	rest.Width -= sidebar.Width
	return append([]Region{sidebar}, stack(state, rest)...)
}

// stack splits an area between the query pane and the results drawer below it.
func stack(state State, area Region) []Region {
	query, results := area, area
	query.Pane, results.Pane = Query, Results

	if area.Height < minHeightForDrawer {
		if state.Focus == Results {
			return []Region{results}
		}
		return []Region{query}
	}
	if state.ResultsHidden && state.Focus != Results {
		return []Region{query}
	}
	results.Height = area.Height * 2 / 5
	query.Height -= results.Height
	results.Y += query.Height
	return []Region{query, results}
}
