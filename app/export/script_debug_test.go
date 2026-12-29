package export

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/script/bytecode"
)

func TestDebugDelivery(t *testing.T) {
	p, pl := routeProject(t, false, false)
	snap := Take(pl)
	for _, profile := range []string{bundle.Debug, bundle.Development, bundle.Release} {
		t.Run(profile, func(t *testing.T) {
			out := t.TempDir()
			target := Target{OS: "linux", Arch: "amd64"}
			j := job{p: p, t: target, profile: profile, snap: snap, out: out, l: layoutFor(target, out, p), rep: &Report{}}
			if ds := checkInputs(p, snap, profile, false, &j); Blocking(ds) > 0 {
				t.Fatal(ds)
			}
			if err := j.data(); err != nil {
				t.Fatal(err)
			}
			game, files := mountPreparedGame(t, &j)
			n := 0
			game.Index.Each(func(e *asset.Entry) {
				for _, a := range e.Artifacts {
					if a.Kind != asset.ArtScript || a.Name == "" {
						continue
					}
					n++
					b, err := files.ReadFile(a.Path)
					if err != nil || bytes.Contains(b, []byte(p.Root)) || bytes.Contains(b, []byte("package cache")) {
						t.Fatal("source or path in player", a.Name, err)
					}
					mod, err := bytecode.DecodeDebug(b)
					if profile != bundle.Debug {
						if err == nil {
							t.Fatal("debug data leaked", a.Name)
						}
					} else if err != nil || mod.Package != a.Name {
						t.Fatal(a.Name, err)
					}
				}
			})
			if n == 0 {
				t.Fatal("no scripts shipped")
			}
			g, err := player.Open(player.Config{Headless: true, NoProfile: true, Logger: log.Nop(), Data: j.l.data, FrameTime: 1.0 / 60})
			if err != nil {
				t.Fatal(err)
			}
			defer g.Close()
			if !g.Step() || len(g.Scripts.Faults()) != 0 {
				t.Fatal(g.Scripts.Faults())
			}
		})
	}
	file := filepath.Join(p.Root, choiceScript)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, bytes.Replace(raw, []byte("supply"), []byte("spare"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	j := job{p: p, t: webTarget, profile: bundle.Debug, snap: snap, rep: &Report{}}
	if ds := checkInputs(p, snap, bundle.Debug, false, &j); !hasDiagnostic(ds, CodeScripts) || j.debugScripts != nil {
		t.Fatal("stale debug image", ds)
	}
}

func TestReleaseScriptReferences(t *testing.T) {
	m := bytecode.NewModule("game")
	debug, err := bytecode.EncodeDebug(m)
	if err != nil || checkReleaseScript(debug) == nil || checkReleaseScript([]byte("package game")) == nil {
		t.Fatal("expected plain bytecode only", err)
	}
	for _, ref := range []string{"scripts/lift.aes", "", "/home/test/lift.aes", "../other/lift.aes", "C:/scripts/lift.aes", "scripts\\lift.aes"} {
		m.Functions = []bytecode.Function{{Name: "Start", File: ref}}
		if err := checkReleaseScript(bytecode.Encode(m)); (err == nil) != (ref == "scripts/lift.aes" || ref == "") {
			t.Errorf("%q: %v", ref, err)
		}
	}
}
