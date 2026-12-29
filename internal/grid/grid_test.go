package grid

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"flat9.dev/nvsql/internal/db"
)

func text(s string) db.Value { return db.Value{Kind: db.Text, Text: s} }

func TestText(t *testing.T) {
	tests := []struct {
		value db.Value
		want  string
	}{
		{db.Value{}, "NULL"},
		{text("NULL"), "NULL"},
		{text(""), ""},
		{db.Value{Kind: db.Number, Text: "18446744073709551615"}, "18446744073709551615"},
		{db.Value{Kind: db.Binary, Text: "\x00\xffa"}, "0x00ff61"},
		{db.Value{Kind: db.Binary}, "0x"},
		{text("a\nb\tc\r"), "a␊b␉c␍"},
		{text("\x1b[31mred\x07"), "␛[31mred␇"},
		{text("a\u009bb\u202ec\xffd"), "a�b�c�d"},
		{text("naïve 日本 👩‍💻"), "naïve 日本 👩‍💻"},
		{text(strings.Repeat("x", 40)), strings.Repeat("x", 40)},
		{text(strings.Repeat("x", 41)), strings.Repeat("x", 39) + "…"},
		{db.Value{Kind: db.Binary, Text: strings.Repeat("a", 20)}, "0x" + strings.Repeat("61", 18) + "6…"},
	}
	for _, tt := range tests {
		if got := Text(tt.value); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt.value, got, tt.want)
		}
		if width := lipgloss.Width(Text(tt.value)); width > MaxWidth {
			t.Errorf("%q is %d wide", tt.want, width)
		}
	}
}

// Documents of many megabytes are common in databases, and every key press
// draws the visible ones again. So the cost must not grow with the size, however
// fast the machine is.
func TestHugeValuesAreCheap(t *testing.T) {
	cost := func(kind db.Kind, size int) time.Duration {
		value := db.Value{Kind: kind, Text: strings.Repeat("日本\n", size/len("日本\n"))}
		fastest := time.Hour // the others were interrupted
		for range 20 {
			begin := time.Now()
			Text(value)
			fastest = min(fastest, time.Since(begin))
		}
		return fastest
	}
	for _, kind := range []db.Kind{db.Text, db.Binary} {
		small, huge := cost(kind, 4<<10), cost(kind, 32<<20)
		if huge > 10*small+time.Millisecond {
			t.Errorf("kind %d: %v for 4 kB, but %v for 32 MB", kind, small, huge)
		}
	}
}

func TestWidths(t *testing.T) {
	result := db.Result{Columns: []string{"id", "a long name", "", strings.Repeat("n", 60)}, Rows: [][]db.Value{
		{text("1234"), text("x"), text(""), {}},
		{{}, text("日本語日本語日"), text(""), {}},
	}}
	if got, want := Widths(result), []int{4, 14, 1, MaxWidth}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestScrollRows(t *testing.T) {
	for _, tt := range []struct{ top, cursor, visible, count, want int }{
		{0, 0, 5, 100, 0}, {0, 4, 5, 100, 0}, {0, 5, 5, 100, 1}, {10, 12, 5, 100, 10},
		{10, 9, 5, 100, 9}, {0, 99, 5, 100, 95}, {95, 99, 20, 100, 80}, {3, 0, 5, 2, 0},
		{0, 7, 0, 100, 7}, {0, 0, 5, 0, 0},
	} {
		if got := ScrollRows(tt.top, tt.cursor, tt.visible, tt.count); got != tt.want {
			t.Errorf("%+v: got %d", tt, got)
		}
	}
}

// Columns: the cursor's must be in sight, the first visible one moves no more
// than needed, and it is never past the cursor.
func TestScrollColumns(t *testing.T) {
	widths := []int{4, 10, 40, 1, 7, 12, 3, 40, 2}
	for visible := 1; visible < 140; visible++ {
		for left := range widths {
			for cursor := range widths {
				got := ScrollColumns(left, cursor, widths, visible)
				span := func(from int) int {
					total := -Gap
					for _, width := range widths[from : cursor+1] {
						total += width + Gap
					}
					return total
				}
				switch {
				case got > cursor || got < 0:
					t.Fatalf("visible %d, left %d, cursor %d: got %d", visible, left, cursor, got)
				case got != cursor && span(got) > visible:
					t.Fatalf("visible %d, left %d, cursor %d: got %d, cursor out of sight", visible, left, cursor, got)
				case cursor >= left && got < left, cursor < left && got != cursor, got > left && span(got-1) <= visible:
					t.Fatalf("visible %d, left %d, cursor %d: got %d, moved too far", visible, left, cursor, got)
				}
			}
		}
	}
	if got := ScrollColumns(3, 0, nil, 10); got != 0 {
		t.Errorf("no columns: %d", got)
	}
}
