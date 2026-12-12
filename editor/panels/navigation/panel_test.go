package navigation

import "testing"

func TestBakePreservesSeedAndTileIdentity(t *testing.T) {
	var calls int
	p := New(Deps{BakeCave: func(seed int64, size int32, tile uint32) error {
		calls++
		if seed != -9007199254740993 || size != 32 || tile != 4294967295 {
			t.Fatalf("bake inputs %d %d %d", seed, size, tile)
		}
		return nil
	}})
	p.seed, p.wallTile = "-9007199254740993", "4294967295"
	if err := p.bake(); err != nil {
		t.Fatal(err)
	}
	for _, tile := range []string{"0", "-1", "4294967296", "1.5", ""} {
		p.wallTile = tile
		if err := p.bake(); err == nil {
			t.Fatalf("accepted tile %q", tile)
		}
	}
	p.wallTile, p.seed = "1", "9223372036854775808"
	if err := p.bake(); err == nil || calls != 1 {
		t.Fatalf("invalid input reached bake: calls=%d err=%v", calls, err)
	}
}

func TestTerrainLineInputUsesExactCellCoordinates(t *testing.T) {
	var calls int
	p := New(Deps{PaintTerrain: func(fx, fy, tx, ty, v int32) error {
		calls++
		if fx != -2147483648 || fy != -33 || tx != -2147483647 || ty != -32 || v != 0 {
			t.Fatalf("terrain inputs %d,%d -> %d,%d value %d", fx, fy, tx, ty, v)
		}
		return nil
	}})
	p.terrainFrom, p.terrainTo, p.terrainValue = "-2147483648, -33", "-2147483647, -32", "0"
	if err := p.paintTerrain(); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"2147483648,0", "2", "1.5,4", "1,2,3", ""} {
		p.terrainFrom = text
		if err := p.paintTerrain(); err == nil || calls != 1 {
			t.Fatalf("invalid cell %q reached terrain brush", text)
		}
	}
}
