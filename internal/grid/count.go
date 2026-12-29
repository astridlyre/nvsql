package grid

import "strconv"

// Count writes 1 row, 2 rows, 1,000 rows.
func Count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return Digits(n) + " " + noun
}

// Digits writes 1,000.
func Digits(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}
