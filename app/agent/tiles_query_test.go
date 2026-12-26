package agent

import (
	"go.akarpov.ru/aego/format/aetext"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/project"
)

func moveNavigationFixture(t *testing.T, data []byte, id string) []byte {
	t.Helper()
	doc, err := aetext.Parse(data, "placement")
	if err != nil {
		t.Fatal(err)
	}
	node := doc.Block("node", id)
	if node == nil || node.Block("transform", "") == nil {
		t.Fatalf("fixture has no transform for %s", id)
	}
	node.Block("transform", "").SetField("position", aetext.List(aetext.Int(10), aetext.Int(20)))
	return aetext.Write(doc)
}

func TestRelayQueryUsesPreparedTileAndWorldPlacement(t *testing.T) {
	root := t.TempDir()
	p := &project.Project{Root: root, Name: "Relay", Module: "relay", Version: 1, DefaultSpace: project.Space2D}
	if _, err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	const file = "scenes/east_relay.aescene"
	for _, rel := range []string{file, "assets/relay.aetileset", "assets/relay.aetileset.meta"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "examples", "topdown", rel))
		if err != nil {
			t.Fatal(err)
		}
		if rel == file {
			data = moveNavigationFixture(t, data, "70d0000000000000000000000000f401")
		}
		if err := os.WriteFile(filepath.Join(root, rel), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	args := Args{"file": file, "node": "#70d0000000000000000000000000f401", "from-x": 4, "from-y": 2, "to-x": 5, "to-y": 2, "radius": "0.15"}
	out, err := Run(s, "tiles.query-path", args)
	if err != nil {
		t.Fatal(err)
	}
	v := out.Value.(map[string]any)
	path := v["waypoints"].([]mathx.Vec2)
	if len(path) == 0 || path[len(path)-1] != mathx.V2(10, 19.5) || v["totalCost"] != float32(0.5) {
		t.Fatalf("query failed to cross the authored tile at its world position: %+v", v)
	}
	args["mask"] = 2
	out, err = Run(s, "tiles.query-path", args)
	if err != nil {
		t.Fatal(err)
	}
	if out.Value.(map[string]any)["status"] == v["status"] {
		t.Fatal("an incompatible navigation mask still reached the crossing")
	}
	args["mask"] = "4294967296"
	if _, err = Run(s, "tiles.query-path", args); err == nil {
		t.Fatal("oversized navigation mask accepted")
	}
}

func TestMeshQueryReturnsWorldRouteAcrossCopperWalkway(t *testing.T) {
	root := t.TempDir()
	p := &project.Project{Root: root, Name: "Copper", Module: "topdown", Version: 1, DefaultSpace: project.Space2D}
	if _, err := p.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	const file = "scenes/east_cache.aescene"
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", "topdown", file))
	if err != nil {
		t.Fatal(err)
	}
	data = moveNavigationFixture(t, data, "70d0000000000000000000000000f310")
	if err := os.WriteFile(filepath.Join(root, file), data, 0644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	args := Args{"file": file, "node": "Copper walkway", "from-x": "8", "from-y": "20", "to-x": "12", "to-y": "20", "radius": "0.18"}
	out, err := Run(s, "tiles.query-mesh", args)
	if err != nil {
		t.Fatal(err)
	}
	v := out.Value.(map[string]any)
	pts := v["waypoints"].([]mathx.Vec2)
	if v["status"] != "Success" || len(pts) < 3 || pts[0] != mathx.V2(8, 20) || pts[len(pts)-1] != mathx.V2(12, 20) || len(v["sourceHash"].(string)) != 64 {
		t.Fatalf("unexpected baked route: %+v", v)
	}
	args["radius"] = "NaN"
	if _, err := Run(s, "tiles.query-mesh", args); err == nil {
		t.Fatal("accepted a nonfinite radius")
	}
}
