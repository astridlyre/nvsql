package app

import (
	"reflect"
	"testing"

	"flat9.dev/nvsql/internal/config"
	"flat9.dev/nvsql/internal/db"
	"flat9.dev/nvsql/internal/sqltext"
)

var shop = db.Schema{Current: "main", Tables: []db.Table{{Namespace: "main", Name: "users"}}}

func TestSchemaIsLoaded(t *testing.T) {
	state := connected()
	state.Profiles[0].Syntax = sqltext.Syntax{Reshaping: []string{"create"}}
	load := LoadSchema{Connection: 1}
	runs := func(statement string, answer Event) []Event {
		return []Event{QueryRequested{Text: statement, Selected: true, For: ToRun}, answer}
	}
	tests := []struct {
		name   string
		events []Event
		want   int // times it is loaded
	}{
		{"after a statement that changes it", runs("CREATE table x (a int)", QueryFinished{ID: 1}), 1},
		{"not after others", runs("select 1", QueryFinished{ID: 1}), 0},
		{"not when it failed", runs("create table x", QueryFailed{ID: 1}), 0},
		{"when asked to", keys("ctrl+w h ctrl+l"), 1},
	}
	for _, tt := range tests {
		_, effects := play(state, tt.events)
		loads := 0
		for _, effect := range effects {
			if effect == Effect(load) {
				loads++
			}
		}
		if loads != tt.want {
			t.Errorf("%s: loaded %d times, want %d: %#v", tt.name, loads, tt.want, effects)
		}
	}

	// As soon as there is a connection.
	opening, _ := play(atQuery(local), keys("ctrl+w h enter"))
	if _, effects := play(opening, []Event{ConnectionOpened{ID: 1}}); !reflect.DeepEqual(effects, []Effect{load}) {
		t.Errorf("on connecting: %#v", effects)
	}
	if _, effects := play(atQuery(local), keys("ctrl+w h ctrl+l")); effects != nil {
		t.Errorf("without a connection: %#v", effects)
	}
}

// Suggesting tables of another database would be worse than none.
func TestSchemaBelongsToItsConnection(t *testing.T) {
	state, _ := play(connected(), []Event{SchemaLoaded{Connection: 1, Schema: shop}})
	if !reflect.DeepEqual(state.Schema, shop) {
		t.Fatalf("schema = %+v", state.Schema)
	}
	state, _ = play(state, keys("ctrl+w h - j enter"))
	if state.Schema.Tables != nil {
		t.Errorf("kept after switching: %+v", state.Schema)
	}
	if state, _ = play(state, []Event{SchemaLoaded{Connection: 1, Schema: shop}}); state.Schema.Tables != nil {
		t.Errorf("a late one was taken: %+v", state.Schema)
	}
}

func TestCompletion(t *testing.T) {
	ask := CompletionRequested{ID: 7, Text: "select * from u", Cursor: 15}
	state, _ := play(connected(), []Event{SchemaLoaded{Connection: 1, Schema: shop}})
	_, effects := play(state, []Event{ask})
	offer, ok := effects[0].(OfferCompletions)
	if !ok || offer.ID != 7 || len(offer.Completions.Items) != 1 || offer.Completions.Items[0].Insert != "users" {
		t.Errorf("effects = %#v", effects)
	}
	// Neovim waits for an answer, so there always is one.
	_, effects = play(atQuery(config.Profile{Name: "x"}), []Event{ask})
	if len(effects) != 1 || effects[0].(OfferCompletions).ID != 7 {
		t.Errorf("not connected: %#v", effects)
	}
}

// Neovim waits for this one too.
func TestDescriptions(t *testing.T) {
	ask := DescriptionRequested{ID: 7, Text: "select * from users", Cursor: 15}
	with, _ := play(connected(), []Event{SchemaLoaded{Connection: 1, Schema: shop}})
	dropped, _ := play(with, []Event{ConnectionChecked{ID: 1, Problem: "gone"}})
	for name, tt := range map[string]struct {
		state State
		want  string
	}{
		"connected": {with, "users · table · 0 columns"}, "dropped": {dropped, "users · table · 0 columns"}, "no connection": {atQuery(local), ""},
	} {
		if _, effects := Update(tt.state, ask); !reflect.DeepEqual(effects, []Effect{OfferDescription{ID: 7, Text: tt.want}}) {
			t.Errorf("%s: %#v", name, effects)
		}
	}
}
