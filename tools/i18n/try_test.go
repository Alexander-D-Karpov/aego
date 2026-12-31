package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Check the browser build graph so a shared widget cannot acquire a desktop-only translation.
func TestTryControlTranslations(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "list", "-tags", "aego_editor,aego_try", "-deps", "-f", `{{if .Module}}{{if .Module.Main}}{{range .GoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}`, "./cmd/aego-try")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Try packages: %v: %s", err, out)
	}
	files := map[string]bool{}
	for f := range strings.SplitSeq(string(out), "\n") {
		if f = strings.TrimSpace(f); f != "" {
			files[filepath.Clean(f)] = true
		}
	}
	keys, errs := scanSources(root, files)
	for _, err := range errs {
		t.Error(err)
	}
	if keys["editor.docsview.play"] == nil {
		t.Fatal("missing Try toolbar from source set")
	}
	for id, k := range keys {
		dir := catalogDir(id)
		if dir == engineDir || dir == dataDir {
			t.Errorf("%s: %s only ships with the desktop editor", k.Pos, id)
		}
	}
}
