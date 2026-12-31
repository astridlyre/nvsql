package app

import "testing"

// What comes after the end may start nothing: nobody would stop it any more.
func TestNothingStartsAfterTheEnd(t *testing.T) {
	early, effects := play(New(), []Event{Terminated{}})
	if len(only[Exit](effects)) != 1 {
		t.Fatalf("%#v", effects)
	}
	late := []Event{Resized{Width: 100, Height: 40}, KeyPressed{Key: "enter"}, Ticked{}, EditorExited{}, Resized{Width: 50, Height: 20}, Terminated{}}
	if _, effects := play(early, late); len(effects) != 0 {
		t.Errorf("%#v", effects)
	}
	if _, effects := play(browsing(), append([]Event{Terminated{}}, late...)); len(effects) != len(only[Exit](effects))+len(only[Remember](effects)) {
		t.Errorf("%#v", effects)
	}
}
