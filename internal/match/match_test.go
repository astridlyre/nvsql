package match

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFits(t *testing.T) {
	for _, tt := range []struct {
		pattern string
		yes, no []string
	}{
		{"", []string{"", "anything"}, nil},
		{"   ", []string{"", "anything"}, nil},
		{"items", []string{"items", "order_items", "ITEMS", "select * from items"}, []string{"item", "it_xems", ""}},
		{"oi", []string{"order_items", "select 1 from order_items", "OrderItems", "point", "old_big_items"}, []string{"origin", "orders items", "o i", "order_x"}},
		{"ordit", []string{"order_items"}, []string{"order_x_t"}},
		{"cust ord", []string{"orders of customers", "customer_orders", "cust ord"}, []string{"customers", "orders"}},
		{"Ord", []string{"Orders", "x_Ord"}, []string{"orders", "ORDERS"}}, // a capital means it, as in a search
		{"o.id", []string{"select o.id"}, []string{"o_id", "oxid"}},
		{"count(*)", []string{"select COUNT(*) from t"}, []string{"count(1)"}},
		{"über", []string{"Über uns", "x_über"}, []string{"uber"}},
		{"a a", []string{"a"}, []string{"b"}},
	} {
		pattern := Parse(tt.pattern)
		for _, text := range tt.yes {
			if _, ok := pattern.Rank(text); !ok {
				t.Errorf("%q doesn't find %q", tt.pattern, text)
			}
		}
		for _, text := range tt.no {
			if _, ok := pattern.Rank(text); ok {
				t.Errorf("%q finds %q", tt.pattern, text)
			}
		}
	}
}

// From best to worst.
func TestOrder(t *testing.T) {
	for pattern, want := range map[string][]string{
		"item":     {"item", "items", "order_item", "myitem"},
		"order":    {"order", "orders", "old_order", "reorder"},
		"oi":       {"oi", "oil", "old_oil", "point", "order_items"},
		"cust ord": {"cust ord", "customer orders", "customer_orders"},
		"id":       {"select id from t", "select ids from t", "select t_id from t", "select paid from t"},
	} {
		previous := Rank(-1)
		for _, text := range want {
			rank, ok := Parse(pattern).Rank(text)
			if !ok || rank <= previous {
				t.Errorf("%q: %q has %d after %d", pattern, text, rank, previous)
			}
			previous = rank
		}
	}
	// What is in the name counts more than what is in the text.
	name, _ := Parse("top").Rank("stopped", "select 1")
	text, _ := Parse("top").Rank("x", "top")
	both, ok := Parse("top one").Rank("top", "select one")
	if name >= text || !ok || both <= name {
		t.Errorf("name %d, text %d, both %d %v", name, text, both, ok)
	}
	first, _ := Parse("id").Rank("paid, id")
	if only, _ := Parse("id").Rank("id"); first != only {
		t.Error("the best place in a text decides, not the first")
	}
	if _, ok := Parse("top").Rank(); ok {
		t.Error("nothing fits")
	}
}

func TestSpans(t *testing.T) {
	for _, tt := range []struct{ pattern, text, want string }{
		{"item", "items of order_item", "[item]s of order_[item]"},
		{"oi", "x order_items", "x [o]rder_[i]tems"},
		{"ord cust", "customer_orders", "[cust]omer_[ord]ers"},
		{"ab bc", "xabcx", "x[abc]x"},
		{"a", "aaa", "[aaa]"},
		{"ordit", "Order_Items", "[Ord]er_[It]ems"},
		{"zz a", "a", "[a]"}, // only what is there
		{"", "a", "a"},
	} {
		var got strings.Builder
		at := 0
		for _, span := range Parse(tt.pattern).Spans(tt.text) {
			fmt.Fprintf(&got, "%s[%s]", tt.text[at:span[0]], tt.text[span[0]:span[1]])
			at = span[1]
		}
		if got.WriteString(tt.text[at:]); got.String() != tt.want {
			t.Errorf("%q in %q: %s", tt.pattern, tt.text, got.String())
		}
	}
}

// Typing on only ever takes things away, or a list would jump back and forth.
func TestTypingOnOnlyNarrows(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // only makes texts
	text := func(letters string, size int) string {
		var b strings.Builder
		all := []rune(letters)
		for range random.IntN(size + 1) {
			b.WriteRune(all[random.IntN(len(all))])
		}
		return b.String()
	}
	found, initials := 0, 0
	for range 200_000 {
		where, typed := text("aabbAB__ .é", 12), []rune(text("aabbAB_ é", 5))
		_, before := Parse("").Rank(where)
		for i := range typed {
			pattern := Parse(string(typed[:i+1]))
			_, now := pattern.Rank(where)
			if now && !before {
				t.Fatalf("%q finds %q, but not without the last letter", string(typed[:i+1]), where)
			}
			spans := pattern.Spans(where)
			if now && !pattern.Empty() {
				found++
				if len(spans) == 0 {
					t.Fatalf("%q finds %q, but not where", string(typed[:i+1]), where)
				}
				if !strings.Contains(strings.ToLower(where), strings.ToLower(strings.TrimSpace(string(typed[:i+1])))) {
					initials++
				}
			}
			end := -1
			for _, span := range spans {
				if span[0] <= end || span[1] <= span[0] || span[1] > len(where) || !utf8.ValidString(where[span[0]:span[1]]) {
					t.Fatalf("%q in %q: %v", string(typed[:i+1]), where, spans)
				}
				end = span[1]
			}
			before = now
		}
	}
	if found < 10_000 || initials < 1000 {
		t.Errorf("found only %d, %d of them not as they are", found, initials)
	}
}

// Rank gives up early on what lacks the letters, and Spans doesn't. So they have to
// agree, also about letters whose small or capital form is plain ASCII: K and ſ.
func TestGivingUpEarlyMissesNothing(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // only makes texts
	text := func(letters string, size int) string {
		all := []rune(letters)
		made := make([]rune, 1+random.IntN(size))
		for i := range made {
			made[i] = all[random.IntN(len(all))]
		}
		return string(made)
	}
	fits := 0
	for range 300_000 {
		where, typed := text("ksKSé_.\u212a\u017f1", 8), text("ksKSé_\u212a\u017f1", 4)
		_, ok := Parse(typed).Rank(where)
		if places := Parse(typed).Spans(where); ok != (len(places) > 0) {
			t.Fatalf("%q in %q: %v, at %v", typed, where, ok, places)
		}
		if ok {
			fits++
		}
	}
	if fits < 10_000 {
		t.Errorf("only %d fit", fits)
	}
}

// Every key has to answer at once, also in the longest history.
func BenchmarkRank(b *testing.B) {
	text := strings.Repeat("xaerial_databases, ", 440)
	for _, pattern := range []string{"a", "a a", "zq", "base"} {
		b.Run(pattern, func(b *testing.B) {
			for b.Loop() {
				Parse(pattern).Rank(text)
			}
		})
	}
}

func FuzzMatch(f *testing.F) {
	f.Add("cust oi", "select * from customer_order_items")
	f.Fuzz(func(t *testing.T, pattern, text string) {
		p := Parse(pattern)
		rank, ok := p.Rank(text)
		if again, _ := p.Rank(text); again != rank || rank < 0 {
			t.Fatalf("%d, then %d", rank, again)
		}
		spans := p.Spans(text)
		if ok && !p.Empty() && len(spans) == 0 {
			t.Fatal("found, but not where")
		}
		if !slices.IsSortedFunc(spans, func(a, b [2]int) int { return a[0] - b[0] }) || !reflect.DeepEqual(spans, p.Spans(text)) {
			t.Fatal(spans)
		}
	})
}
