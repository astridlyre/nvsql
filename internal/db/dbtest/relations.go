package dbtest

import (
	"context"
	"fmt"
	"reflect"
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
	session.must("create trigger "+trigger+" after insert on "+parent+" for each row begin delete from "+child+" where 1 = 0; end", plenty)

	object := func(kind db.ObjectKind, name string) db.Object {
		return db.Object{Namespace: schema.Current, Kind: kind, Name: name}
	}
	ofChild := db.Reference{From: []string{"x", "y"}, To: []string{"b", "a"}, Details: []string{"on delete cascade", "on update set null"}}
	itself := db.Reference{Other: object(db.BaseTable, parent), From: []string{"up_b", "up_a"}, To: []string{"b", "a"}}
	toParent, fromChild := ofChild, ofChild
	toParent.Other, fromChild.Other = object(db.BaseTable, parent), object(db.BaseTable, child)
	for name, want := range map[string]db.About{
		parent: {RefersTo: []db.Reference{itself}, ReferredBy: []db.Reference{itself, fromChild}, Triggers: []db.TableTrigger{{Object: object(db.Trigger, trigger), When: "after insert"}}},
		child:  {RefersTo: []db.Reference{toParent}},
	} {
		got, err := inspector.About(timeout(t), object(db.BaseTable, name))
		if err != nil {
			t.Fatalf("About: %v", err)
		}
		got.Indexes = nil
		for _, references := range [][]db.Reference{got.RefersTo, got.ReferredBy} {
			for i := range references {
				references[i].Name = "" // the database made it up, or has none
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", name, got, want)
		}
	}

	definition, err := inspector.Definition(timeout(t), object(db.Trigger, trigger))
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	session.must("drop trigger "+trigger, plenty)
	session.must(definition, plenty) // the proof is that it makes the same again
}
