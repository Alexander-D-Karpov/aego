package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComponentStudioLinksAppearOnRealGeneratedComponentPages(t *testing.T) {
	dir := t.TempDir()
	for _, lang := range []string{"en", "ru"} {
		for _, lesson := range []string{"first-sprite", "export"} {
			p := filepath.Join(dir, "asset-studio", lang, lesson)
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(p, "index.html"), []byte("guide"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	exp := fixture()
	for i := range exp.Entries {
		if exp.Entries[i].ID == "engine.SpriteRenderer" {
			exp.Entries[i].Component = &ComponentInfo{}
		}
	}
	if _, err := Build(exp, dir, Options{StudioURL: "https://example.com/r/test/", StudioGuides: true}); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct{ page, path, text string }{
		{"ref/engine.SpriteRenderer.html", `href="https://example.com/r/test/examples/first-sprite/?lang=en"`, "Draw your first sprite"},
		{"ru/ref/engine.SpriteRenderer.html", `href="https://example.com/r/test/examples/first-sprite/?lang=ru"`, "Первый спрайт"},
	} {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(spec.page)))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "asset-studio/") || !strings.Contains(string(data), spec.path) || !strings.Contains(string(data), spec.text) {
			t.Errorf("%s missing localized component link", spec.page)
		}
	}
}
