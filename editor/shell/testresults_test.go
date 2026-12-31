package shell

import (
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
)

func TestScenarioLocationsExpireWithScene(t *testing.T) {
	types := scene.NewTypes(schema.NewRegistry())
	docs := document.NewManager(document.Options{Root: t.TempDir(), Types: types})
	a := &App{ctx: &context.Editor{Docs: docs}}
	req := context.TestRequest{File: "tests/scenarios/example.scenario.json"}
	ordinary := a.captureTestInputs(context.TestRequest{File: "scripts/example_test.aes"})
	current := a.captureTestInputs(req)
	newScene := func() *document.SceneDocument {
		return docs.New("scenes/main.aescene", scene.New(types, nil, scene.Options{}))
	}
	d := newScene()
	if current() || !ordinary() {
		t.Fatal("dirty scene should invalidate only the scenario")
	}
	a.testsCurrent = a.captureTestInputs(req)
	a.invalidateTestResults()
	if a.testRun.Stale {
		t.Fatal("expired before close")
	}
	if err := docs.Close(d.ID, true); err != nil {
		t.Fatal(err)
	}
	newScene()
	a.invalidateTestResults()
	if !a.testRun.Stale || a.testsCurrent != nil || a.testRevision != 1 {
		t.Fatal("closed scene still owns the results")
	}
}
