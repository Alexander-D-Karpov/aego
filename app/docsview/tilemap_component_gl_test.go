//go:build aego_editor && aego_gltest && linux && cgo && !aego_nonative

package docsview

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"aego/app/playground"
	"aego/engine/docs/democheck"
)

// A standalone sprite once hid an empty tile layer in this example. Check the
// actual Game View after each edit and pixel-identical restoration after Reset.
func TestAqueductTileEditsChangeGameView(t *testing.T) {
	testRenderedPropertyActions(t, "tiles.Tilemap2D", "", "")
}

func TestSpritePropertyEditsChangeGameView(t *testing.T) {
	testRenderedPropertyActions(t, "engine.SpriteRenderer", "", "")
}

func TestSelectedTryExperiment(t *testing.T) {
	component := os.Getenv("AEGO_TRY_COMPONENT")
	if component == "" {
		t.Skip("Select a component with make try-experiment COMPONENT=engine.SpriteRenderer")
	}
	testRenderedPropertyActions(t, component, os.Getenv("AEGO_TRY_EXPERIMENT"), os.Getenv("AEGO_TRY_ENVIRONMENT"))
}

func testRenderedPropertyActions(t *testing.T, component, experiment, environment string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	var contracts []democheck.Contract
	for _, id := range strings.Split(component, ",") {
		id = strings.TrimSpace(id)
		entry, ok := p.Docs().Get(id)
		if !ok || entry.Demo == nil {
			t.Fatalf("missing %s example", id)
		}
		contract := *entry.Demo
		if experiment != "" {
			contract.Actions = nil
			for _, action := range entry.Demo.Actions {
				if action.ID == experiment || action.Field == experiment {
					contract.Actions = append(contract.Actions, action)
				}
			}
			if len(contract.Actions) == 0 {
				t.Fatalf("%s has no action or property %q", id, experiment)
			}
		}
		contracts = append(contracts, contract)
	}
	switch environment {
	case "", "native", "chromium", "firefox", "all":
	default:
		t.Fatalf("unknown Try environment %q", environment)
	}
	ctx := t.Context()
	if environment == "" || environment == "all" || environment == "native" {
		for _, contract := range contracts {
			if err := democheck.ProbeActions(ctx, contract, "native", &nativeTryRunner{p: p}); err != nil {
				t.Errorf("%s: %v", contract.ComponentID, err)
			}
		}
		if environment == "native" {
			return
		}
	}
	site := os.Getenv("AEGO_TRY_SITE")
	if site == "" {
		if environment != "" {
			t.Fatal("browser experiment requires a built site in AEGO_TRY_SITE")
		}
		return
	}
	proc, err := startBrowserProcess(ctx, site, filepath.Join("..", "..", "tools", "websmoke", "try-contract.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := proc.close(); err != nil {
			t.Error(err)
		}
	}()
	runner := browserTryRunner{p: p, process: proc}
	for _, env := range []string{"chromium", "firefox"} {
		if environment != "" && environment != "all" && environment != env {
			continue
		}
		t.Run(env, func(t *testing.T) {
			for _, contract := range contracts {
				t.Run(contract.ComponentID, func(t *testing.T) {
					if err := democheck.ProbeActions(t.Context(), contract, env, &runner); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}
