//go:build aego_export_smoke && !js

package export

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

// Serve just the published directory, with the source unmounted for the entire browser session.
func checkWebPlayer(t *testing.T, root string, r *Report, p *project.Project, game, scenario string) {
	t.Helper()
	checkWebGame(t, root, r, p, game, scenario, "")
}

func checkWebGame(t *testing.T, root string, r *Report, p *project.Project, game, scenario, replay string) {
	t.Helper()
	if r.Target != "web" || r.Binary != WebWasm || r.BinaryGzip <= 0 || r.BinarySize <= r.BinaryGzip {
		t.Fatalf("invalid web target %q %s (%d/%d)", r.Target, r.Binary, r.BinaryGzip, r.BinarySize)
	}
	raw, err := os.ReadFile(filepath.Join(r.Out, bundle.DataDir, bundle.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	data, err := bundle.DecodeData(raw, bundle.ManifestFile)
	if err != nil || data.Profile != r.Profile || data.Game.MainScene.String() != r.StartScene {
		t.Fatal("web bundle and build report differ", err)
	}
	var screens []ScreenCheck
	if scenario == "profile" && r.Profile == bundle.Development {
		screens = webPreflight(t, p, game)
	}
	viewport, err := json.Marshal(screens)
	if err != nil {
		t.Fatal(err)
	}
	moved := p.Root + ".offline"
	if err := os.Rename(p.Root, moved); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(moved, p.Root); err != nil {
			t.Fatal(err)
		}
	}()
	server := httptest.NewServer(http.FileServer(http.Dir(r.Out)))
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "node", "tools/websmoke/build-profile.mjs", server.URL+"/", game, r.Profile, scenario, data.Game.ApplicationID(), r.StartScene, string(viewport), replay)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser %s/%s: %v\n%s", game, r.Profile, err, out)
	}
	logWebChecks(t, out)
}

func logWebChecks(t *testing.T, out []byte) {
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		t.Log(line)
	}
}

func webPreflight(t *testing.T, p *project.Project, game string) []ScreenCheck {
	t.Helper()
	snap, done, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var screens []ScreenCheck
	for _, mode := range []string{project.BuildServer, project.BuildMobile} {
		checked := 0
		for _, b := range p.Builds {
			if b.Mode != mode {
				continue
			}
			pre := checkPreflight(t, p, snap, b)
			if mode == project.BuildMobile {
				screens = pre.Screens
			}
			checked++
		}
		if checked != 2 {
			t.Fatal("expected preset and copy", mode, checked)
		}
		t.Logf("preflight %s/web/%s checked", game, mode)
	}
	return screens
}
