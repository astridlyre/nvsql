package grid

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
)

func TestFind(t *testing.T) {
	for _, tt := range []struct {
		text, pattern string
		start, end    int
	}{
		{"customers", "tom", 3, 6},
		{"CUSTOMERS", "tom", 3, 6},
		{"customers", "Tom", -1, -1}, // a capital means it
		{"cusTomers", "Tom", 3, 6},
		{"a.b*c", ".b*", 1, 4}, // not a regular expression
		{"ab", "abc", -1, -1},
		{"aab", "ab", 1, 3},
		{"ÄÖÜ straße", "öü", 2, 6},
		{"straßE", "sse", -1, -1},
		{"", "a", -1, -1},
		{"abc", "", -1, -1},
		{"\xff\xfeAb", "ab", 2, 4},
	} {
		if start, end := Find(tt.text, tt.pattern); start != tt.start || end != tt.end {
			t.Errorf("%q in %q: %d to %d, want %d to %d", tt.pattern, tt.text, start, end, tt.start, tt.end)
		}
	}
}

// It agrees with the slow and simple way.
func TestFindMissesNothing(t *testing.T) {
	random := rand.New(rand.NewPCG(4, 5)) //nolint:gosec // only makes up text
	letters := []rune("aAbBéÉ 日")
	word := func(length int) string {
		var b strings.Builder
		for range length {
			b.WriteRune(letters[random.IntN(len(letters))])
		}
		return b.String()
	}
	for range 20000 {
		text, pattern := word(random.IntN(12)), word(1+random.IntN(3))
		want := strings.Index(text, pattern)
		if !strings.ContainsFunc(pattern, unicode.IsUpper) {
			want = strings.Index(strings.ToLower(text), pattern) // these keep their size
		}
		if got, end := Find(text, pattern); got != want || got >= 0 && !strings.EqualFold(text[got:end], pattern) {
			t.Fatalf("%q in %q: %d to %d, want %d", pattern, text, got, end, want)
		}
	}
}

// The worst case: as much as a result can hold, without a match.
func BenchmarkFind(b *testing.B) {
	text := strings.Repeat("some text and more, ", 1<<20/20)
	b.SetBytes(int64(len(text)))
	for b.Loop() {
		Find(text, "sometimes")
	}
}
