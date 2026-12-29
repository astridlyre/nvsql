package app

// Region is the part of the screen a pane covers, in cells, with the space and
// the lines around its content.
type Region struct {
	Pane                Pane
	X, Y, Width, Height int
}

// margins is the space a pane keeps around its content. The sidebar's right
// side has the line next to it, the top of the results the line above them.
// The cells of the results have a space on either side, so that they line up
// with the text above.
var margins = map[Pane]struct{ top, left, right int }{
	Sidebar: {top: 1, left: 1, right: 2},
	Query:   {top: 1, left: 2, right: 1},
	Results: {top: 1, left: 1},
}

// Inside returns the part of the region for the content.
func (r Region) Inside() Region {
	m := margins[r.Pane]
	r.X, r.Y = r.X+m.left, r.Y+m.top
	r.Width, r.Height = max(r.Width-m.left-m.right, 0), max(r.Height-m.top, 0)
	return r
}

// StatusHeight is the number of rows kept for the status bar at the bottom.
const StatusHeight = 1

const (
	// Below these sizes there is only room for one side of a split.
	minWidthForSidebar = 60
	minHeightForDrawer = 10

	minSidebarWidth = 24
	maxSidebarWidth = 40
)

// HeaderHeight is the number of rows the column names take in the results.
const HeaderHeight = 1

// insideOf returns the space for a pane's content, if the pane is in sight.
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

// minHeightForHeading leaves room for the list and a question below it.
const minHeightForHeading = 6

// HasHeading says whether there is room for a heading above the list.
func HasHeading(inside Region) bool { return inside.Height >= minHeightForHeading }

// ListHeight is the number of lines the sidebar has for its list.
func ListHeight(inside Region) int {
	if HasHeading(inside) {
		return inside.Height - 1
	}
	return max(inside.Height, 1)
}
