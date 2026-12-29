package sqltext

import (
	"slices"
	"strings"
)

// Quoted writes a name so that it is one, whatever is in it.
func (s Syntax) Quoted(name string) string {
	for _, quote := range slices.Backward(s.Quotes) {
		if quote.Names && quote.Open == quote.Close {
			return quote.Around(name)
		}
	}
	return name
}

// Around puts a name in quotes.
func (q Quote) Around(name string) string {
	end := string(q.Close)
	return string(q.Open) + strings.ReplaceAll(name, end, end+end) + end
}

// Browsing is the statement that reads a table, or "" if we can't tell.
func (s Syntax) Browsing(namespace, name string) string {
	table := s.Quoted(name)
	if namespace != "" {
		table = s.Quoted(namespace) + "." + table
	}
	return strings.Replace(s.Browse, "<table>", table, 1)
}
