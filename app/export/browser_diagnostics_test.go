//go:build aego_export_smoke && !js

package export

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/runtime/bundle"
)

func TestBrowserDiagnostics(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	project := profileProject(t, "template")
	rep := standaloneBuild(t, Options{Project: project, Engine: root, Target: "web", Profile: bundle.Release,
		Out: filepath.Join(t.TempDir(), "release")})
	checkWebPlayer(t, root, rep, project, "template", "diagnostics")
}

func TestBrowserConsent(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	goPath, err := goRoot()
	if err != nil {
		t.Fatal(err)
	}
	js, err := wasmExecPath(goPath)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(work, "stats.wasm")
	build := exec.CommandContext(t.Context(), "go", "test", "-c", "-o", bin, "./core/stats")
	build.Dir = root
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><link rel="icon" href="data:,"><script src="/wasm_exec.js"></script>`))
	})
	mux.HandleFunc("GET /wasm_exec.js", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, js) })
	mux.HandleFunc("GET /stats.wasm", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, bin) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cmd := exec.CommandContext(t.Context(), "node", "tools/websmoke/diagnostics.mjs", srv.URL)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser diagnostics: %v\n%s", err, out)
	}
	logWebChecks(t, out)
}
