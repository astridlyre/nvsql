package screen

// Change is one step in updating a Screen.
//
//sumtype:decl
type Change interface{ isChange() }

type (
	// Resize sets the grid size, keeping what still fits.
	Resize struct{ Width, Height int }
	// Clear blanks the grid.
	Clear struct{}
	// Draw writes cells from a position to the right.
	Draw struct {
		At    Position
		Cells []Cell
	}
	// Scroll moves the rows of a region up, or down if Lines is negative.
	// Bottom and Right are exclusive.
	Scroll struct{ Top, Bottom, Left, Right, Lines int }
	// MoveCursor places the cursor.
	MoveCursor struct{ To Position }
	// DefineStyle gives a highlight id its look.
	DefineStyle struct {
		ID      int
		Style   Style
		Palette Style // the same with palette colours
	}
	// SetDefault sets the default colours.
	SetDefault struct{ Style Style }
	// DefineCarets sets the cursor look for every mode.
	DefineCarets struct{ Carets []Caret }
	// ChangeMode reports a new mode and its index into the carets.
	ChangeMode struct {
		Name  string
		Caret int
	}
	// SetBusy hides or shows the cursor.
	SetBusy struct{ Busy bool }
)

func (Resize) isChange()       {}
func (Clear) isChange()        {}
func (Draw) isChange()         {}
func (Scroll) isChange()       {}
func (MoveCursor) isChange()   {}
func (DefineStyle) isChange()  {}
func (SetDefault) isChange()   {}
func (DefineCarets) isChange() {}
func (ChangeMode) isChange()   {}
func (SetBusy) isChange()      {}
