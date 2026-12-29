package complete

import (
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

func TestDescribe(t *testing.T) {
	const (
		users = "users · table · 3 columns\n\nid          int\nname        int\ncreated_at  int"
		stats = "user_stats · view · 2 columns\n\nuser_id  int\nvisits   int"
		log   = "logs.events · table · 2 columns\n\nat       int\nmessage  int"
	)
	tests := []struct{ name, text, want string }{
		{"a table", "select * from us|ers", users},
		{"at its first letter", "select * from |users", users},
		{"at its last letter", "select * from user|s where 1", users},
		{"whatever the case", "SELECT * FROM US|ERS", users},
		{"a view", "select * from user_st|ats", stats},
		{"while the rest is missing", "describe us|ers", users},
		{"in quotes", "select * from `us|ers`", users},
		{"on its quote", "select * from |`users`", users},
		{"of another database", "select * from logs.ev|ents", log},
		{"of another database, in quotes", "select * from `logs`.`ev|ents`", log},
		{"an alias where it is made", "select * from users |u", users},
		{"an alias where it is used", "select |u.name from users u", users},
		{"a table in front of a column", "select us|ers.name from users", users},
		{"an alias that hides a table", "select ord|ers.id from users orders", users},

		{"a column", "select na|me from users", "users.name  int"},
		{"a column after an alias", "select u.na|me from users u, orders", "users.name  int"},
		{"a column in quotes", "select `odd| name` from `order`", "order.odd name  int"},
		{"a column that two tables have", "select i|d from users, orders", "users.id   int\norders.id  int"},
		{"a column of another database", "select logs.events.a|t from logs.events", "logs.events.at  int"},
		{"a column in the next clause", "select * from users where 1 and na|me = 2", "users.name  int"},
		{"a column rather than a table", "select ord|er from t join orders", ""},

		{"the columns of with", "with r (a, b) as (select 1, 2) select * from |r", "r · from this statement · 2 columns\n\na\nb"},
		{"only this statement", "select na|me from orders; select 1 from users", ""},
		{"a column that isn't there", "select nope| from users", ""},
		{"a table that isn't there", "select * from no|pe", ""},
		{"a keyword", "sel|ect * from users", ""},
		{"a function", "select co|unt(*) from users", ""},
		{"a text", "select 'us|ers' from users", ""},
		{"a comment", "select 1 -- us|ers", ""},
		{"a space", "select * from users | ", ""},
		{"nothing", "|", ""},
	}
	for _, tt := range tests {
		cursor := strings.Index(tt.text, "|")
		if got := Describe(strings.Replace(tt.text, "|", "", 1), cursor, syntax, schema); got != tt.want {
			t.Errorf("%s: %s\ngot:\n%s\nwant:\n%s", tt.name, tt.text, got, tt.want)
		}
	}
}

func TestDescriptionsAreCleaned(t *testing.T) {
	nasty := db.Schema{Tables: []db.Table{{Name: "t", Columns: []db.Column{{Name: "a\x1b[31m\nb", Type: "enum('" + strings.Repeat("é", 500) + "')"}}}}}
	got := Describe("select * from t", 14, syntax, nasty)
	lines := strings.Split(got, "\n")
	if len(lines) != 3 || strings.Contains(got, "\x1b") || !strings.HasPrefix(lines[2], "a␛[31m␊b") || len([]rune(lines[2])) > 100 {
		t.Errorf("%q", got)
	}
}

func FuzzDescribe(f *testing.F) {
	f.Add("with a (b) as (select `x`.y from (a.b c, d)) insert into q (", 20)
	f.Fuzz(func(t *testing.T, text string, cursor int) { Describe(text, cursor, syntax, schema) })
}
