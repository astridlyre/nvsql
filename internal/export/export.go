// Package export writes rows down in formats that other programs read.
package export

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/grid"
)

// JSON writes a row as an object on one line, its columns in their order.
func JSON(columns []string, row []db.Value) string {
	return object(distinct(columns), row)
}

func object(names []string, row []db.Value) string {
	fields := make([]string, len(row))
	for i, value := range row {
		fields[i] = quoteJSON(names[i]) + ":" + jsonValue(value)
	}
	return "{" + strings.Join(fields, ",") + "}"
}

// distinct numbers repeated names, as a join gives them. An object would keep
// only the last.
func distinct(columns []string) []string {
	names := make([]string, len(columns))
	for i, name := range columns {
		names[i] = name
		for n := 2; slices.Contains(names[:i], names[i]) || n > 2 && slices.Contains(columns, names[i]); n++ {
			names[i] = fmt.Sprintf("%s_%d", name, n)
		}
	}
	return names
}

func jsonValue(value db.Value) string {
	switch {
	case value.Kind == db.Null:
		return "null"
	case value.Kind == db.Number && json.Valid([]byte(value.Text)):
		return value.Text // not through a float, which would lose digits
	}
	return quoteJSON(grid.Whole(value))
}

func quoteJSON(text string) string {
	var quoted strings.Builder
	encoder := json.NewEncoder(&quoted)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(text) // a string always works
	return strings.TrimSuffix(quoted.String(), "\n")
}

// CSV writes a row as one line, without a line end. NULL is an empty field, and
// an empty text a quoted one.
func CSV(row []db.Value) string {
	fields := make([]string, len(row))
	for i, value := range row {
		if value.Kind != db.Null {
			fields[i] = quoteCSV(grid.Whole(value))
		}
	}
	return strings.Join(fields, ",")
}

// CSVNames writes the names of the columns as a line of CSV.
func CSVNames(columns []string) string {
	names := make([]db.Value, len(columns))
	for i, name := range columns {
		names[i] = db.Value{Kind: db.Text, Text: name}
	}
	return CSV(names)
}

func quoteCSV(text string) string {
	if text != "" && !strings.ContainsAny(text, ",\"\r\n") && strings.TrimSpace(text) == text {
		return text
	}
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
}
