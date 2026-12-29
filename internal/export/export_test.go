package export

import (
	"encoding/csv"
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

func text(s string) db.Value   { return db.Value{Kind: db.Text, Text: s} }
func number(s string) db.Value { return db.Value{Kind: db.Number, Text: s} }

func TestJSON(t *testing.T) {
	for _, tt := range []struct {
		name    string
		columns []string
		row     []db.Value
		want    string
	}{
		{"kinds, in order", []string{"z", "a", "m"}, []db.Value{number("1"), {}, text("x")}, `{"z":1,"a":null,"m":"x"}`},
		{"every digit", []string{"a", "b", "c"}, []db.Value{number("18446744073709551615"), number("1.10"), number("1e+100")}, `{"a":18446744073709551615,"b":1.10,"c":1e+100}`},
		{"what JSON has no number for", []string{"a", "b"}, []db.Value{number("0042"), number("NaN")}, `{"a":"0042","b":"NaN"}`},
		{"text that looks like something else", []string{"a", "b"}, []db.Value{text("1"), text("null")}, `{"a":"1","b":"null"}`},
		{"quotes and lines", []string{`a"b`}, []db.Value{text("\"x\"\n<b> & 日本")}, `{"a\"b":"\"x\"\n<b> & 日本"}`},
		{"binary", []string{"a"}, []db.Value{{Kind: db.Binary, Text: "\x00\xff"}}, `{"a":"0x00ff"}`},
		{"a join has names twice", []string{"id", "id", "id_2", "id"}, []db.Value{number("1"), number("2"), number("3"), number("4")}, `{"id":1,"id_3":2,"id_2":3,"id_4":4}`},
	} {
		if got := JSON(tt.columns, tt.row); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}
}

func TestCSV(t *testing.T) {
	for _, tt := range []struct {
		name string
		row  []db.Value
		want string
	}{
		{"plain", []db.Value{number("1.10"), text("two words"), text("日本")}, "1.10,two words,日本"},
		{"null is not empty text", []db.Value{{}, text(""), text("NULL")}, `,"",NULL`},
		{"special", []db.Value{text("a,b"), text(`say "x"`), text("a\nb"), text("a\rb"), text(" x ")}, "\"a,b\",\"say \"\"x\"\"\",\"a\nb\",\"a\rb\",\" x \""},
		{"binary", []db.Value{{Kind: db.Binary, Text: "\x00\xff"}}, "0x00ff"},
	} {
		if got := CSV(tt.row); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

// Whatever is in a row, other programs must read the same out of it.
func TestOthersReadTheSame(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pieces := []string{"a", ",", `"`, "\n", "\r", "\t", " ", "'", ";", "=", "\\", "日", "👍", "<", "\x00", "\x1b", "{", "\u2028"}
	for range 3000 {
		columns, row, values := []string{}, []db.Value{}, []string{}
		for i := range 1 + random.IntN(4) {
			var value strings.Builder
			for range random.IntN(6) {
				value.WriteString(pieces[random.IntN(len(pieces))])
			}
			columns, row, values = append(columns, string(rune('a'+i))), append(row, text(value.String())), append(values, value.String())
		}

		var object map[string]string
		if err := json.Unmarshal([]byte(JSON(columns, row)), &object); err != nil || len(object) != len(values) {
			t.Fatalf("%q: %v", values, err)
		}
		for i, name := range columns {
			if object[name] != values[i] {
				t.Fatalf("JSON made %q of %q", object[name], values[i])
			}
		}

		records, err := csv.NewReader(strings.NewReader(CSV(row))).ReadAll()
		want := make([]string, len(values))
		for i := range values {
			want[i] = strings.ReplaceAll(values[i], "\r\n", "\n") // which is what this reader does
		}
		if err != nil || len(records) != 1 || !reflect.DeepEqual(records[0], want) {
			t.Fatalf("CSV made %q of %q, %v", records, want, err)
		}
	}
}
