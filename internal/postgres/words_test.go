package postgres

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/db/dbtest"
)

// Every phrase has to be the start of real SQL. To describe a statement PostgreSQL only
// reads it, and complains about the end if more has to follow.
func TestPhrasesAreSQL(t *testing.T) {
	s := server(t)
	parse := func(sql string) error {
		_, err := s.describe(t.Context(), sql)
		var refusal complaint
		if errors.As(err, &refusal) && refusal.Code == "42601" && !strings.Contains(refusal.Message, "at end of input") {
			return err
		}
		return nil
	}
	dbtest.Phrases(t, syntax, parse)
	dbtest.Snippets(t, syntax, parse)
}

// known asks the server for its keywords, and which kind each is, and for its types.
func known(t *testing.T) (words map[string]string, types map[string]bool) {
	s := server(t)
	words, types = map[string]string{}, map[string]bool{}
	for _, row := range s.first(t, "select word, catcode::text from pg_get_keywords()", db.Limit{Rows: 1 << 12, Bytes: 1 << 20}).Rows {
		words[row[0].Text] = row[1].Text
	}
	for _, row := range s.first(t, "select typname from pg_type where typnamespace = 'pg_catalog'::regnamespace", db.Limit{Rows: 1 << 12, Bytes: 1 << 20}).Rows {
		types[row[0].Text] = true
	}
	return words, types
}

// A word that is reserved and missing here gives SQL that doesn't run. Too many only give
// quotes that nobody needs.
func TestReservedWords(t *testing.T) {
	words, types := known(t)
	for word, kind := range words {
		if (kind == "R" || kind == "T") && !slices.Contains(reserved, word) {
			t.Errorf("%s is reserved", word)
		}
	}
	for _, word := range reserved {
		if kind, ok := words[word]; ok && kind != "R" && kind != "T" {
			t.Errorf("%s is not reserved, only %q", word, kind)
		}
	}
	s := server(t)
	for word := range words { // whether it is a column is up to the parser, not to its list
		if slices.Contains(reserved, word) {
			continue
		}
		if fields, err := s.describe(t.Context(), "select "+word+" from (select 1 as \""+word+"\") x"); err != nil || len(fields) != 1 || fields[0].TableOID != 0 {
			t.Errorf("select %s: %v", word, err)
		}
	}
	names := slices.Concat(pseudoTypes, []string{"serial", "bigserial", "smallserial"})
	for _, word := range slices.Concat(keywords, dataTypes) {
		if words[word] == "" && !types[word] && !slices.Contains(names, word) {
			t.Errorf("%s is no keyword", word)
		}
	}
	for i, word := range keywords {
		if slices.Contains(keywords[:i], word) {
			t.Errorf("%s is there twice", word)
		}
	}
	for _, word := range dataTypes {
		if _, err := s.describe(t.Context(), "select null::"+word); err != nil && !slices.Contains(names, word) && word != "double" {
			t.Errorf("no type: %v", err)
		}
	}
}

// Neovim's colours for PostgreSQL are a file of ours, so its words must be real too.
func TestColouredWordsAreReal(t *testing.T) {
	words, types := known(t)
	text, err := os.ReadFile("../nvim/postgres.vim")
	if err != nil {
		t.Fatal(err)
	}
	coloured := map[string]bool{}
	for _, line := range regexp.MustCompile(`(?m)^syntax keyword \w+ (.*)$`).FindAllStringSubmatch(string(text), -1) {
		for word := range strings.FieldsSeq(line[1]) {
			if words[word] == "" && !types[word] && !strings.HasSuffix(word, "serial") && !slices.Contains(plpgsql, word) &&
				!slices.Contains(reserved, word) { // which has those of later versions too
				t.Errorf("%s is no keyword", word)
			}
			coloured[word] = true
		}
	}
	for word, kind := range words {
		if kind == "R" && !coloured[word] {
			t.Errorf("%s has no colour", word)
		}
	}
	// These are what people call their columns.
	for _, word := range []string{"name", "value", "data", "type", "id", "version", "owner", "content", "location", "position", "status", "count"} {
		if coloured[word] {
			t.Errorf("%s is coloured", word)
		}
	}
}

// plpgsql are words of the language that functions are written in.
var plpgsql = strings.Fields("raise exception notice perform elsif loop while exit continue foreach diagnostics found query strict")
