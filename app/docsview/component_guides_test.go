//go:build aego_editor

package docsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/engine/docs"
	"go.akarpov.ru/aego/engine/module"
)

// Build the reference catalog from authored guides before adding any component demos.
func authoredGuides(t *testing.T) []docs.Entry {
	t.Helper()
	dirs, err := filepath.Glob("../../modules/*/res/docs")
	if err != nil {
		t.Fatal(err)
	}
	var sources docs.Sources
	for _, dir := range dirs {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		guideFS := fstest.MapFS{}
		for _, file := range files {
			name := file.Name()
			if file.IsDir() || strings.HasSuffix(name, ".ru.md") {
				continue
			}
			switch filepath.Ext(name) {
			case ".md", docs.TryExt, docs.TryScriptExt:
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				guideFS[name] = &fstest.MapFile{Data: data}
			}
		}
		sources.Docs = append(sources.Docs, module.DocSource{Owner: filepath.Base(filepath.Dir(filepath.Dir(dir))), FS: guideFS, Dir: dir})
	}
	var guides []docs.Entry
	for _, e := range docs.Assemble(sources).All() {
		if e.Kind == docs.Page && e.Try != "" {
			guides = append(guides, e)
		}
	}
	if len(guides) == 0 {
		t.Fatal("no authored Try guides discovered")
	}
	return guides
}

func TestComponentTryGuidesPreserveAuthoredScenes(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range authoredGuides(t) {
		t.Run(want.ID, func(t *testing.T) {
			guide, ok := p.Docs().Get(want.ID)
			if !ok {
				t.Fatal("guide not found")
			}
			if guide.Try != want.Try {
				t.Errorf("scene differs from the guide in %s", want.Location.Source)
			}
			if guide.TryScript != want.TryScript {
				t.Errorf("script differs from the guide in %s", want.Location.Source)
			}
			if guide.TrySelect != want.TrySelect {
				t.Errorf("selection = %q, want %q", guide.TrySelect, want.TrySelect)
			}
			id := want.TrySelect
			if want.ID == "render2d/materials" {
				id = "engine.MaterialOverride"
			}
			if id == "" {
				return
			}
			component, ok := p.Docs().Get(id)
			if !ok || component.Demo == nil || component.Try == "" || component.Try == guide.Try {
				t.Fatalf("%s needs its distinct executable component demo", id)
			}
		})
	}
	for _, problem := range p.Docs().Problems() {
		if problem.Error {
			t.Fatalf("documentation registry error: %+v", problem)
		}
	}
}
