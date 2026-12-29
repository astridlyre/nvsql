package db

import (
	"math"
	"strconv"
)

// FormatFloat writes a number with as many digits as it takes to tell it from
// its neighbours, and with an exponent only if it is very large or small.
func FormatFloat(number float64, bits int) string {
	format := byte('f')
	if size := math.Abs(number); size != 0 && (size < 1e-5 || size >= 1e21) {
		format = 'e'
	}
	return strconv.FormatFloat(number, format, -1, bits)
}
