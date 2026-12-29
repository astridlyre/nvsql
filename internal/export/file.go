package export

import "flat9.dev/nvsql/internal/db"

// Format is a kind of file. It is also what the file's name ends with.
type Format string

const (
	JSONFile Format = "json"
	CSVFile  Format = "csv"
)

// Layout says how to write a file row by row, so that nobody has to hold all of
// it: Head, then each row after what goes before it, then Tail.
type Layout struct {
	Head, First, Between, Tail string
	Row                        func(values []db.Value) string
}

// Layouts makes the layout of each format for a result with these columns.
var Layouts = map[Format]func(columns []string) Layout{
	JSONFile: func(columns []string) Layout {
		names := distinct(columns)
		return Layout{Head: "[", First: "\n", Between: ",\n", Tail: "\n]\n", Row: func(values []db.Value) string { return object(names, values) }}
	},
	CSVFile: func(columns []string) Layout {
		return Layout{Head: CSVNames(columns), First: "\n", Between: "\n", Tail: "\n", Row: func(values []db.Value) string {
			if line := CSV(values); line != "" {
				return line
			}
			return `""` // a NULL alone would be an empty line, which readers skip
		}}
	},
}
