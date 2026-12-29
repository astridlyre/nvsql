package complete

import (
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

// In the lists of columns, _ stands for a space.
var spaced = strings.NewReplacer("_", " ")

// linked has foreign keys of every shape.
var linked = func() db.Schema {
	to := func(namespace, name, from, to string) db.Reference {
		parts := strings.Fields(from)
		for i := range parts {
			parts[i] = spaced.Replace(parts[i])
		}
		return db.Reference{Other: db.Object{Namespace: namespace, Kind: db.BaseTable, Name: name}, From: parts, To: strings.Fields(to)}
	}
	return db.Schema{Current: "shop", Tables: []db.Table{
		{Namespace: "shop", Name: "users", Columns: columns("id", "boss"), RefersTo: []db.Reference{to("shop", "users", "boss", "id")}},
		{Namespace: "shop", Name: "orders", Columns: columns("id", "buyer", "seller"), RefersTo: []db.Reference{to("shop", "users", "buyer", "id"), to("shop", "users", "seller", "id")}},
		{Namespace: "shop", Name: "items", Columns: columns("shop", "nr", "odd name"), RefersTo: []db.Reference{to("shop", "parts", "shop nr", "s n"), to("logs", "events", "odd_name", "at")}},
		{Namespace: "shop", Name: "parts", Columns: columns("s", "n")},
		{Namespace: "shop", Name: "unclear", RefersTo: []db.Reference{to("shop", "parts", "x", "")}},
		{Namespace: "logs", Name: "events", Columns: columns("at")},
		{Namespace: "logs", Name: "users", Columns: columns("id")},
	}}
}()

// joining is the syntax with the words that matter here.
var joining = func() sqltext.Syntax {
	with := syntax
	with.Keywords = append(slices.Clone(syntax.Keywords), "on", "join", "union")
	return with
}()

// The wants are the conditions, in order.
func TestJoins(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []string
	}{
		{"both keys", "select * from users u join orders o on |", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"the other way round", "select * from orders o join users u on |", []string{"u.id = o.buyer", "u.id = o.seller"}},
		{"without aliases", "select * from users join orders on |", []string{"orders.buyer = users.id", "orders.seller = users.id"}},
		{"with itself", "select * from users a join users b on |", []string{"b.boss = a.id", "b.id = a.boss"}},
		{"with itself, but no names to tell them apart", "select * from users join users on |", nil},
		{"several columns", "select * from parts p left join items i on |", []string{"i.shop = p.s and i.nr = p.n"}},
		{"in capitals", "SELECT * FROM parts p JOIN items i ON |", []string{"i.shop = p.s AND i.nr = p.n"}},
		{"in another database, with quotes", "select * from logs.events e join items i on |", []string{"i.`odd name` = e.at"}},
		{"the same name in another database", "select * from logs.users u join orders o on |", nil},
		{"the third table", "select * from users u join orders o on o.buyer = u.id join users v on |", []string{"v.boss = u.id", "v.id = u.boss", "v.id = o.buyer", "v.id = o.seller"}},
		{"more joins follow", "select * from users u join orders o on | join parts p on 1", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"a where follows", "select * from users u join orders o on |\nwhere u.id = 1", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"first letters", "select * from users u join orders o on o|", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"after the alias", "select * from users u join orders o on o.s|", []string{"seller = u.id"}},
		{"beginning with the other one", "select * from users u join orders o on u|", []string{"u.id = o.buyer", "u.id = o.seller"}},
		{"after the other alias", "select * from users u join orders o on u.|", []string{"id = o.buyer", "id = o.seller"}},
		{"in quotes", "select * from users u join orders o on `o|", nil},
		{"nothing in common", "select * from users u join parts p on |", nil},
		{"a key we don't understand", "select * from parts p join unclear x on |", nil},
		{"not in a where", "select * from users u join orders o on o.buyer = u.id where |", nil},
		{"not after and", "select * from users u join orders o on o.id = 1 and |", nil},
		{"in a subquery", "select * from users u where 1 in (select 1 from orders o join parts p on |)", nil},
		{"after a subquery", "select * from (select * from users u) x join orders o on |", nil},
		{"after a join with a subquery", "select * from users u join (select * from parts p) x on 1 join orders o on |", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"a subquery is joined", "select * from users u join orders o on 1 join (select 1) x on |", nil},
		{"after a union", "select * from users u union select * from parts p join orders o on |", nil},
		{"a name from with", "with users as (select 1) select * from users u join orders o on |", nil},
		{"an update", "update users u join orders o on | set u.id = 1", []string{"o.buyer = u.id", "o.seller = u.id"}},
		{"an index", "create index x on |", nil},
		{"on duplicate key", "insert into orders select * from users on |", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cursor := strings.Index(tt.text, "|")
			got := At(strings.Replace(tt.text, "|", "", 1), cursor, joining, linked)
			var joins []string
			other := false
			for _, item := range got.Items {
				if item.Kind != Join {
					other = true
					continue
				}
				if other {
					t.Errorf("%q comes after something else", item.Insert)
				}
				joins = append(joins, item.Insert)
			}
			if !slices.Equal(joins, tt.want) {
				t.Errorf("%s\ngot  %q\nwant %q", tt.text, joins, tt.want)
			}
		})
	}
}

// The ordinary names still follow, for any other condition.
func TestJoinsLeaveTheRest(t *testing.T) {
	text := "select * from users u join orders o on "
	got := At(text, len(text), joining, linked)
	if !slices.ContainsFunc(got.Items, func(i Item) bool { return i.Insert == "buyer" }) {
		t.Errorf("%+v", got.Items)
	}
}
