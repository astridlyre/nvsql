package export

import (
	"encoding/csv"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
)

func write(format Format, columns []string, rows ...[]db.Value) string {
	layout := Layouts[format](columns)
	text, before := layout.Head, layout.First
	for _, row := range rows {
		text += before + layout.Row(row)
		before = layout.Between
	}
	return text + layout.Tail
}

func TestFiles(t *testing.T) {
	columns := []string{"id", "a,b", "id"}
	first, second := []db.Value{number("1"), text("x\ny"), {}}, []db.Value{number("2.50"), text(""), text(`"`)}
	for _, tt := range []struct {
		format Format
		rows   [][]db.Value
		want   string
	}{
		{JSONFile, nil, "[\n]\n"},
		{JSONFile, [][]db.Value{first}, "[\n" + `{"id":1,"a,b":"x\ny","id_2":null}` + "\n]\n"},
		{JSONFile, [][]db.Value{first, second}, "[\n" + `{"id":1,"a,b":"x\ny","id_2":null},` + "\n" + `{"id":2.50,"a,b":"","id_2":"\""}` + "\n]\n"},
		{CSVFile, nil, "id,\"a,b\",id\n"},
		{CSVFile, [][]db.Value{first, second}, "id,\"a,b\",id\n1,\"x\ny\",\n2.50,\"\",\"\"\"\"\n"},
	} {
		if got := write(tt.format, columns, tt.rows...); got != tt.want {
			t.Errorf("%s:\n%s\nwant\n%s", tt.format, got, tt.want)
		}
	}
}

// Other programs have to find as many rows as we wrote. An empty line is none.
func TestNoRowGetsLost(t *testing.T) {
	for _, rows := range [][][]db.Value{{}, {{{}}}, {{{}}, {text("")}, {{}}}, {{text("\n")}, {text(" ")}}} {
		var objects []map[string]any
		if err := json.Unmarshal([]byte(write(JSONFile, []string{"a"}, rows...)), &objects); err != nil || len(objects) != len(rows) {
			t.Errorf("JSON of %v: %v, %v", rows, objects, err)
		}
		records, err := csv.NewReader(strings.NewReader(write(CSVFile, []string{"a"}, rows...))).ReadAll()
		if err != nil || len(records) != len(rows)+1 || !reflect.DeepEqual(records[0], []string{"a"}) {
			t.Errorf("CSV of %v: %q, %v", rows, records, err)
		}
	}
}

// What is copied is what a file would have, so that both read the same.
func TestText(t *testing.T) {
	columns, rows := []string{"a", "b"}, [][]db.Value{{number("1"), text("x")}, {{}, text("y\n")}}
	for format := range Layouts {
		file := write(format, columns, rows...)
		if got := Text(format, columns, rows); got == "" || got+"\n" != file {
			t.Errorf("%s: %q, want %q", format, got, file)
		}
	}
}
