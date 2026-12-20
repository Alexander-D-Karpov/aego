package module

import "testing"

func TestModuleIDSegments(t *testing.T) {
	for _, id := range []string{"a", "game.overlay", "my_game2.a.b_3", "a._", "", "a..b", ".core", "mod.", "2mod", "a.9b", "A.b", "ń", "x\ny", "a.b\x00", "a-b"} {
		want := id == "a" || id == "game.overlay" || id == "my_game2.a.b_3"
		if validModuleID(id) != want {
			t.Errorf("validModuleID(%q) want %t", id, want)
		}
	}
}
