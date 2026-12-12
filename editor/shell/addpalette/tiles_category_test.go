package addpalette

import "testing"

func TestTilesCategoryIcon(t *testing.T) {
	if got := CategoryIcon("Tiles"); got != "cat.tiles" {
		t.Fatalf("Tiles category icon = %q, want cat.tiles", got)
	}
}
