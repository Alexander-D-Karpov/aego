//go:build !aego_runtime

package tiles

import (
	"math"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestTilemapDiagnosticExampleAndFix(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	data, err := docFiles.ReadFile("res/docs/diagnostics/TIL002.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s, report, err := sceneio.Load(data, "TIL002.aescene", types, nil, sceneio.LoadOptions{KeepIDs: true})
	if err != nil || len(report.Warnings) != 0 {
		t.Fatalf("cannot load diagnostic example: %v, %+v", err, report)
	}
	hasError := func() bool {
		return slices.ContainsFunc(module.ValidateScene(s, nil), func(d problems.Diagnostic) bool {
			return d.Code == CodeInvalidGeometry && d.Severity == problems.Error && d.BlocksPlay
		})
	}
	if !hasError() {
		t.Fatal("example did not produce the documented error")
	}
	id, err := ids.ParseNodeID("54494c30303200000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handle(id)
	tr := s.Local(h)
	tr.Scale = mathx.V2(1, 1)
	s.SetLocal(h, tr)
	s.UpdateTransforms()
	if hasError() {
		t.Fatal("nonzero scale did not fix the diagnostic")
	}
}

func TestDocumentedTiledDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, source, code string
	}{
		{"orientation", `{"orientation":"hexagonal","tilewidth":16,"tileheight":16}`, CodeImportFormat},
		{"dimensions", `{"orientation":"orthogonal","tilewidth":0,"tileheight":16}`, CodeImportFormat},
		{"truncated tile payload", `{"orientation":"orthogonal","tilewidth":16,"tileheight":16,"layers":[{"type":"tilelayer","width":1,"height":1,"encoding":"base64","data":"AQ=="}]}`, CodeImportFormat},
		{"unsupported compression", `{"orientation":"orthogonal","tilewidth":16,"tileheight":16,"layers":[{"type":"tilelayer","width":1,"height":1,"encoding":"base64","compression":"zstd","data":"AAAAAA=="}]}`, CodeImportLoss},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ImportTiledJSON([]byte(tc.source), nil); err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("expected %s import error, got %v", tc.code, err)
			}
		})
	}
	source := `{"orientation":"orthogonal","tilewidth":16,"tileheight":16,"layers":[
      {"type":"imagelayer","name":"Background"},
      {"type":"objectgroup","objects":[{"id":1,"name":"Ellipse","ellipse":true,"width":8,"height":6}]}
    ]}`
	result, err := ImportTiledJSON([]byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Diags) != 2 || len(result.Objects) != 1 || len(result.Layers) != 0 {
		t.Fatalf("unexpected image/ellipse import: %+v", result)
	}
	for _, d := range result.Diags {
		if d.Code != CodeImportLoss || !d.Warning {
			t.Fatalf("unexpected import warning: %+v", d)
		}
	}
}

func TestPolygonDiagnosticsIdentifyEditableVertices(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	data, err := docFiles.ReadFile("res/docs/try/PolygonMesh2D.aescene")
	if err != nil {
		t.Fatal(err)
	}
	sc, _, err := sceneio.Load(data, "polygon.aescene", types, nil, sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		t.Fatal(err)
	}
	h := sc.Find(sc.Root(), "PolygonMesh")
	p, ok := scene.Get[PolygonMesh2D](sc, h)
	if !ok {
		t.Fatal("demo has no polygon")
	}
	for _, edit := range []func([]PolygonVertex){
		func(v []PolygonVertex) { v[1].ID = v[0].ID },
		func(v []PolygonVertex) { v[0], v[1] = v[1], v[0] },
		func(v []PolygonVertex) { v[0].UV.X = float32(math.Inf(1)) },
		func(v []PolygonVertex) { v[0].Color.A = float32(math.NaN()) },
	} {
		edit(p.Vertices)
		ds := module.ValidateScene(sc, nil)
		if len(ds) != 1 || ds[0].Code != CodeInvalidGeometry || !ds[0].BlocksPlay || ds[0].Subject.Node != sc.ID(h) || ds[0].Subject.Field != NamePolygonMesh+".vertices" {
			t.Fatalf("invalid polygon diagnostics: %+v", ds)
		}
		*p = DefaultPolygonMesh2D()
		if ds := module.ValidateScene(sc, nil); len(ds) != 0 {
			t.Fatalf("valid replacement rejected: %+v", ds)
		}
	}
}
