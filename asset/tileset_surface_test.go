package asset

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

func TestTilePhysicsMetadataSurvivesSourceAndPreparedFormats(t *testing.T) {
	src := []byte(`tileset version=1 tileWidth=16 tileHeight=16 nextTileID=2 {
 tile id=1 {
 physicsLayer=0 physicsMask=0 friction=0 restitution=0.75 sensor=true
 }
 }`)
	d, err := ParseTileSet(src, "surface.aetileset")
	if err != nil {
		t.Fatal(err)
	}
	want := TilePhysicsMeta{Overrides: 15, Restitution: 0.75, Sensor: true}
	if d.Tiles[0].Base.Physics != want {
		t.Fatalf("parsed %+v", d.Tiles[0].Base.Physics)
	}
	text, err := ParseTileSet(MarshalTileSet(d), "saved.aetileset")
	if err != nil || text.Tiles[0].Base.Physics != want {
		t.Fatalf("source round trip %v: %v", text, err)
	}
	b, err := EncodeTileSet(text)
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := DecodeTileSet(b)
	if err != nil || compiled.Tiles[0].Base.Physics != want {
		t.Fatalf("prepared round trip %v: %v", compiled, err)
	}
	// v1 used only the sensor and one-way bits of the same flag byte.
	d.Tiles[0].Base.Physics = TilePhysicsMeta{Friction: 0.45}
	b, err = EncodeTileSet(d)
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint16(b[4:6], 1)
	sum := sha256.Sum256(b[:len(b)-32])
	copy(b[len(b)-32:], sum[:])
	compiled, err = DecodeTileSet(b)
	if err != nil || compiled.Tiles[0].Base.Physics != d.Tiles[0].Base.Physics {
		t.Fatalf("legacy tile physics: %v", err)
	}
}
