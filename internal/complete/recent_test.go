package complete

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

// inserted is what gets suggested at the | in a text.
func inserted(text string, schema db.Schema) []string {
	var inserts []string
	for _, item := range At(strings.Replace(text, "|", "", 1), strings.Index(text, "|"), syntax, schema).Items {
		inserts = append(inserts, item.Insert)
	}
	return inserts
}

func named(names ...string) db.Schema {
	schema := db.Schema{Current: "shop"}
	for _, name := range names {
		schema.Tables = append(schema.Tables, db.Table{Namespace: "shop", Name: name, Columns: columns("id", name+"_id", "first_name", "paid_at")})
	}
	return schema
}

func TestLooseMatches(t *testing.T) {
	schema := named("old_items", "items", "reorderitems", "order_items", "itemsets", "status", "OrderItems")
	schema.Tables = append(schema.Tables, db.Table{Namespace: "shop", Name: "people", Columns: columns("id", "main_id", "the meal")})
	for _, tt := range []struct{ name, text, want string }{
		{"those that start with it, then parts, then the rest", "select * from item|", "items itemsets old_items order_items OrderItems reorderitems"},
		{"in capitals", "SELECT * FROM ITEMS|", "items itemsets old_items order_items OrderItems reorderitems"},
		{"initials", "select * from oi|", "old_items order_items OrderItems"},
		{"one letter starts names only", "select * from i|", "items itemsets"},
		{"two letters also start parts", "select * from it|", "items itemsets old_items order_items OrderItems"},
		{"in the middle it takes three", "select * from tem|", "old_items items reorderitems order_items itemsets OrderItems"},
		{"in quotes", "select * from `ord|", "`order_items` `OrderItems` `reorderitems`"},
		{"after the database", "select * from shop.sets|", "itemsets"},
		{"a column", "select name| from status", "first_name"},
		{"a column after an alias", "select s.at| from status s", "paid_at"},
		{"a column of several", "select nam| from status s join items i", "s.first_name i.first_name"},
		{"before from is typed", "select firs|", "first_name"},
		{"and by a part", "select name|", "first_name"},
		{"keywords and functions start with it", "select * from items i where i.id = 1 rde|", ""},
		{"also in an expression", "select ales| from status", ""},
		{"the word after a value is no name", "select * from status where id na|", ""},
		{"nor after a table", "select * from status na|", ""},
		{"a word in a name", "select me| from people", "`the meal`"},
		{"a finished name stays the first", "select id| from people", "id main_id"}, // or ctrl+y would put in another
		{"unless there is no other", "select main_id| from people", ""},
		{"nothing fits", "select * from zzz|", ""},
		{"a database", "use hop|", "shop"},
	} {
		if got := strings.Join(inserted(tt.text, schema), " "); got != tt.want {
			t.Errorf("%s: %s\ngot  %s\nwant %s", tt.name, tt.text, got, tt.want)
		}
	}
}

// What starts with the typed letters is never below what only contains them, and
// typing on only takes suggestions away.
func TestStartsComeFirst(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 7)) //nolint:gosec // only makes names
	word := func(size int) string {
		letters := make([]byte, 1+random.IntN(size))
		for i := range letters {
			letters[i] = "aabbAB__"[random.IntN(8)]
		}
		return string(letters)
	}
	loose, starting := 0, 0
	for range 3000 {
		var names []string
		for range 12 {
			names = append(names, word(8))
		}
		schema, typed := RecentFirst(named(names...), []Name{{"shop", strings.ToLower(names[3])}}), word(4)
		before := map[string]bool{}
		for size := 2; size <= len(typed); size++ {
			now := map[string]bool{}
			below := ""
			for _, insert := range inserted("select * from "+typed[:size]+"|", schema) {
				now[insert] = true
				switch starts := strings.HasPrefix(strings.ToLower(insert), strings.ToLower(typed[:size])); {
				case starts && below != "":
					t.Fatalf("%q: %s is below %s", typed[:size], insert, below)
				case starts:
					starting++
				default:
					below = insert
					loose++
				}
			}
			for name := range now {
				if size > 3 && !before[name] && name != typed[:size-1] {
					t.Fatalf("%q finds %s, but not without its last letter", typed[:size], name)
				}
			}
			before = now
		}
	}
	if loose < 1000 || starting < 1000 {
		t.Errorf("hardly tried: %d loose, %d starting", loose, starting)
	}
}

func TestTablesOfAStatement(t *testing.T) {
	for statement, want := range map[string][]Name{
		"select * from users u join `Orders` o on u.id = o.id":                                     {{"shop", "users"}, {"shop", "orders"}},
		"select id from users where id in (select user_id from logs.events) union select 1 from a": {{"shop", "users"}, {"logs", "events"}, {"shop", "a"}},
		"with x as (select * from users) select * from x join users":                               {{"shop", "users"}},
		"insert into orders (id) select id from users":                                             {{"shop", "orders"}, {"shop", "users"}},
		"update orders set total = 1":                                                              {{"shop", "orders"}},
		"delete from orders":                                                                       {{"shop", "orders"}},
		"select * from (select 1) x":                                                               nil,
		"select users.id":                                                                          nil,
		"commit":                                                                                   nil,
		"use shop":                                                                                 nil,
		"":                                                                                         nil,
	} {
		if got := Tables(statement, "shop", syntax); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", statement, got, want)
		}
	}
}

func TestRecentFirst(t *testing.T) {
	plain := named("items", "itemsets", "old_items", "order_items")
	recent := RecentFirst(plain, []Name{{"shop", "order_items"}, {"logs", "items"}, {"shop", "itemsets"}, {"shop", "gone"}})
	for text, want := range map[string]string{
		"select * from |":                 "order_items itemsets items old_items",
		"select * from item|":             "itemsets items order_items old_items", // those that start with it stay on top
		"select * from ite|, order_items": "itemsets items order_items old_items",
		"select items|":                   "itemsets_id items_id order_items_id old_items_id",
	} {
		if got := strings.Join(inserted(text, recent), " "); got != want {
			t.Errorf("%s: %s\nwant %s", text, got, want)
		}
	}
	twins := RecentFirst(named("a", "Items", "items"), []Name{{"shop", "items"}}) // some databases tell them apart
	if got := inserted("select * from |", twins); len(got) != 3 || got[0] != "Items" {
		t.Errorf("twins: %q", got)
	}
	if got := RecentFirst(plain, nil); !reflect.DeepEqual(got, plain) {
		t.Error("without a history it changes something")
	}
	if !reflect.DeepEqual(plain, named("items", "itemsets", "old_items", "order_items")) {
		t.Error("it changed the names it was given")
	}
	// They count also when there are too many to suggest them all.
	var names []string
	for i := range 2000 {
		names = append(names, fmt.Sprintf("old_items_%d", i))
	}
	if got := inserted("select * from item|", RecentFirst(named(names...), []Name{{"shop", "old_items_1999"}})); len(got) != MaxItems || got[0] != "old_items_1999" {
		t.Errorf("%d of them, first %s", len(got), got[0])
	}
}
