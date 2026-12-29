package screen

import "testing"

// Whatever arrives, a screen must stay a proper rectangle and never panic.
func FuzzApply(f *testing.F) {
	f.Add([]byte{0, 10, 5, 1, 2, 3, 9, 3, 0, 5, 0, 10, 1})
	f.Add([]byte{0, 3, 3, 3, 0, 200, 0, 200, 255, 0, 1, 1, 1, 0, 0, 9})
	f.Fuzz(func(t *testing.T, data []byte) {
		data = data[:min(len(data), 300)] // longer inputs are only slower
		next := func() int {              // a signed byte, so negative values turn up too
			if len(data) == 0 {
				return 0
			}
			b := int8(data[0])
			data = data[1:]
			return int(b)
		}
		s := Screen{}
		for len(data) > 0 {
			var change Change
			switch next() % 4 {
			case 0:
				change = Resize{Width: next(), Height: next()}
			case 1:
				change = Draw{At: Position{X: next(), Y: next()}, Cells: make([]Cell, max(next(), 0))}
			case 2:
				change = Clear{}
			default:
				change = Scroll{Top: next(), Bottom: next(), Left: next(), Right: next(), Lines: next()}
			}
			s = s.Apply([]Change{change})
			if len(s.Rows) != s.Height {
				t.Fatalf("%#v left %d rows for height %d", change, len(s.Rows), s.Height)
			}
			for _, row := range s.Rows {
				if len(row) != s.Width {
					t.Fatalf("%#v left a row of %d for width %d", change, len(row), s.Width)
				}
			}
		}
	})
}
