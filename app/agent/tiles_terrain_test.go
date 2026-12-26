package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
)

func TestTerrainCommandAcrossChunkBoundary(t *testing.T) {
	s := materialSession(t)
	const file = "scenes/terrain.aescene"
	source := []byte(`scene version=1 {
 node "54494c30303300000000000000000001" name="Ground" {
  component "tiles.Tilemap2D" version=1 {
   tileset=asset("54494c30303300000000000000000042")
   terrainPatterns=[{value=7 required=0 forbidden=0 tile=1}]
  }
 }
}`)
	if err := os.WriteFile(filepath.Join(s.Project.Root, file), source, 0644); err != nil {
		t.Fatal(err)
	}
	_, _, doc, err := s.sceneDisk(file)
	if err != nil {
		t.Fatal(err)
	}
	host := &postCameraHost{doc: doc}
	s.host = host
	args := Args{"file": file, "node": "Ground", "from-x": -33, "from-y": 4, "to-x": -31, "to-y": 4, "value": 7, "dry-run": true}
	before := doc.Bytes()
	if _, err := Run(s, "tiles.paint-terrain", args); err != nil || host.edits != 0 || !bytes.Equal(before, doc.Bytes()) {
		t.Fatalf("preview changed document: %v", err)
	}
	delete(args, "dry-run")
	if _, err := Run(s, "tiles.paint-terrain", args); err != nil {
		t.Fatal(err)
	}
	after := doc.Bytes()
	ref, err := doc.Node("Ground")
	if err != nil {
		t.Fatal(err)
	}
	tm, ok := scene.Get[tiles.Tilemap2D](doc.Scene, ref)
	if !ok {
		t.Fatal("tilemap missing")
	}
	for x := int32(-33); x <= -31; x++ {
		cell := tiles.CellCoord{X: x, Y: 4}
		if tm.IntGridMap()[cell] != 7 || tm.LayerState().GetCell(cell).Ref.Tile != 1 {
			t.Fatalf("missing terrain at %v", cell)
		}
	}
	if _, err := Run(s, "tiles.paint-terrain", args); err != nil || host.edits != 1 {
		t.Fatalf("duplicate stroke: %v, edits %d", err, host.edits)
	}
	gesture := host.last
	if _, err := doc.Apply(gesture.Inverse); err != nil || !bytes.Equal(before, doc.Bytes()) {
		t.Fatalf("undo: %v", err)
	}
	if _, err := doc.Apply(gesture.Redo); err != nil || !bytes.Equal(after, doc.Bytes()) {
		t.Fatalf("redo: %v", err)
	}
	args["value"] = 9
	if _, err := Run(s, "tiles.paint-terrain", args); err == nil || !bytes.Equal(after, doc.Bytes()) {
		t.Fatal("unmatched rule changed scene")
	}
	args["to-x"] = 2147483647
	if _, err := Run(s, "tiles.paint-terrain", args); err == nil || host.edits != 1 {
		t.Fatal("unbounded stroke accepted")
	}
}
