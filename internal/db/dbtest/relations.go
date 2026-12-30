package dbtest

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"flat9.dev/nvsql/internal/db"
)

// knowsRelations checks foreign keys from both ends, and triggers.
func (s Subject) knowsRelations(t *testing.T) {
	session := s.session(t)
	inspector, ok := session.db.(db.Inspector)
	if !ok {
		t.Skip("can't inspect")
	}
	schema, err := session.db.(db.Lister).Schema(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	parent := fmt.Sprintf("related_%d", time.Now().UnixNano())
	child := parent + "_child"
	for _, name := range []string{parent, child} {
		t.Cleanup(func() { _, _ = session.db.Run(context.Background(), "drop table if exists "+name, plenty) })
	}
	trigger := parent + "_log"
	session.must("create table "+parent+" (a int, b int, up_a int, up_b int, primary key (b, a), foreign key (up_b, up_a) references "+parent+" (b, a))", plenty)
	session.must("create table "+child+" (id int primary key, x int, y int, foreign key (x, y) references "+parent+" (b, a) on delete cascade on update set null)", plenty)
	create := cmp.Or(s.Trigger, "create trigger <name> after insert on <table> for each row begin delete from <other> where 1 = 0; end")
	drop := cmp.Or(s.Untrigger, "drop trigger <name>")
	fill := strings.NewReplacer("<name>", trigger, "<table>", parent, "<other>", child)
	session.must(fill.Replace(create), plenty)

	object := func(kind db.ObjectKind, name string) db.Object {
		return db.Object{Namespace: schema.Current, Kind: kind, Name: name}
	}
	ofChild := db.Reference{From: []string{"x", "y"}, To: []string{"b", "a"}, Details: []string{"on delete cascade", "on update set null"}}
	itself := db.Reference{Other: object(db.BaseTable, parent), From: []string{"up_b", "up_a"}, To: []string{"b", "a"}}
	toParent, fromChild := ofChild, ofChild
	toParent.Other, fromChild.Other = object(db.BaseTable, parent), object(db.BaseTable, child)
	listed, err := session.db.(db.Lister).Schema(timeout(t))
	if err != nil {
		t.Fatal(err)
	}
	var ours db.Object // the trigger, as it is listed
	for name, want := range map[string]db.About{
		parent: {RefersTo: []db.Reference{itself}, ReferredBy: []db.Reference{itself, fromChild}, Triggers: []db.TableTrigger{{Object: object(db.Trigger, trigger), When: "after insert"}}},
		child:  {RefersTo: []db.Reference{toParent}},
	} {
		got, err := inspector.About(timeout(t), object(db.BaseTable, name))
		if err != nil {
			t.Fatalf("About: %v", err)
		}
		got.Indexes = nil
		for i := range got.Triggers {
			ours, got.Triggers[i].Object.Of = got.Triggers[i].Object, ""
		}
		at := slices.IndexFunc(listed.Tables, func(t db.Table) bool { return t.Object() == object(db.BaseTable, name) })
		if at < 0 {
			t.Fatalf("%s isn't listed", name)
		}
		// Completion must not have to ask for each table.
		if keys := unnamed(listed.Tables[at].RefersTo); !reflect.DeepEqual(keys, want.RefersTo) {
			t.Errorf("%s is listed with\ngot  %+v\nwant %+v", name, keys, want.RefersTo)
		}
		got.RefersTo, got.ReferredBy = unnamed(got.RefersTo), unnamed(got.ReferredBy)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", name, got, want)
		}
	}

	definition, err := inspector.Definition(timeout(t), ours)
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	session.must(fill.Replace(drop), plenty)
	session.all(definition) // the proof is that it makes the same again
}

// unnamed leaves out the names: the database made them up, or has none.
func unnamed(references []db.Reference) []db.Reference {
	references = slices.Clone(references)
	for i := range references {
		references[i].Name = ""
	}
	return references
}
