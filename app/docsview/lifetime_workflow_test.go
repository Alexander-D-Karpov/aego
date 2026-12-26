//go:build aego_editor

package docsview

import (
	"encoding/json"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/modules/gameplay"
	"go.akarpov.ru/aego/scene"
)

func loadLifetimeTry(t *testing.T) *App {
	t.Helper()
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("gameplay.Lifetime")
	if !ok || e.Demo == nil {
		t.Fatal("Lifetime component contract is absent")
	}
	code, err := p.TryCode(e.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	req, err := json.Marshal(map[string]any{"scene": e.Try, "select": e.TrySelect, "code": code, "prefabs": e.TryPrefabs, "artifacts": e.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("load", req); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	return a
}

func TestLifetimeComponentTryActuallyExpiresAndResets(t *testing.T) {
	a := loadLifetimeTry(t)
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("set", []byte(`{"component":"gameplay.Lifetime","field":"Seconds","value":8}`)); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	sc := a.session.Controller().Scene()
	h := sc.Find(sc.Root(), "Timer")
	life, ok := scene.Get[gameplay.Lifetime](sc, h)
	if !ok || life.Seconds != 8 || life.Remaining <= 0 || life.Remaining >= 8 {
		t.Fatalf("actual Lifetime did not start the shortened countdown: %+v", life)
	}
	if err := a.Step(600); err != nil {
		t.Fatal(err)
	}
	if sc.IsAlive(h) {
		t.Fatal("the Lifetime component did not destroy its node after eight game seconds")
	}
	if reply := a.Call("reset", nil); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	sc = a.session.Controller().Scene()
	h = sc.Find(sc.Root(), "Timer")
	life, ok = scene.Get[gameplay.Lifetime](sc, h)
	if !ok || life.Seconds != 12 || life.Remaining <= 11 {
		t.Fatalf("Reset did not recreate the original running Lifetime: %+v", life)
	}
	if messages := errorsOf(a); len(messages) > 0 {
		t.Fatalf("Lifetime Try runtime errors: %v", messages)
	}
}

func TestLifetimeTryReusesPulseAndResumesClock(t *testing.T) {
	a := loadLifetimeTry(t)
	if r := a.Call("set", []byte(`{"component":"gameplay.Lifetime","field":"Despawn","value":1}`)); r.Error != "" {
		t.Fatal(r.Error)
	}
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	if r := a.Call("control", []byte(`{"enabled":true}`)); r.Error != "" {
		t.Fatal(r.Error)
	}
	advance := func(frames int, keys ...string) {
		t.Helper()
		req, _ := json.Marshal(map[string]any{"keys": keys, "frames": frames})
		if r := a.Call("advance", req); r.Error != "" {
			t.Fatal(r.Error)
		}
		if err := a.Step(frames); err != nil {
			t.Fatal(err)
		}
	}
	sc := a.session.Controller().Scene()
	advance(3, "Space")
	first := sc.Find(sc.Root(), "Pulse")
	if first.IsZero() {
		t.Fatal("the pulse did not spawn")
	}
	advance(45)
	if !sc.IsAlive(first) || sc.Enabled(first) || sc.Find(sc.Root(), "Pool/Pulse") != first {
		t.Fatal("expired pulse was not parked")
	}
	advance(3, "Space")
	life, ok := scene.Get[gameplay.Lifetime](sc, first)
	if !ok || !sc.Enabled(first) || sc.Find(sc.Root(), "Pulse") != first || life.Remaining <= 0 {
		t.Fatal("a second spawn did not reuse the same pulse with a fresh countdown")
	}
	advance(1, "P")
	remaining := life.Remaining
	advance(15)
	if life.Remaining != remaining || !a.session.State().Paused || a.session.State().Held {
		t.Fatal("game pause did not freeze the scaled countdown")
	}
	advance(1, "P")
	advance(45)
	if a.session.State().Paused || sc.Enabled(first) || sc.Find(sc.Root(), "Pool/Pulse") != first {
		t.Fatal("resuming did not allow the reused pulse to expire")
	}
	if lines := errorsOf(a); len(lines) != 0 {
		t.Fatal(lines)
	}
}

func TestLifetimeGuideKeepsPoolExample(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("gameplay/lifetime")
	if !ok || !strings.Contains(e.Try, `script "game.demo.Spawner"`) || !strings.Contains(e.TryScript, "scene.Spawn") || len(e.TryPrefabs) != 1 {
		t.Fatalf("the guide lost its spawning scene, script or prefab: %+v", e)
	}
	code, err := p.TryCode(e.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	req, err := json.Marshal(map[string]any{"scene": e.Try, "select": e.TrySelect, "code": code, "prefabs": e.TryPrefabs, "artifacts": e.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("load", req); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if err := a.Step(200); err != nil {
		t.Fatal(err)
	}
	sc := a.session.Controller().Scene()
	count := 0
	scene.Query1[gameplay.Lifetime](sc).Each(func(_ scene.NodeHandle, _ *gameplay.Lifetime) { count++ })
	if count < 2 {
		t.Fatalf("the guide's prefab spawner has only %d running Lifetime components", count)
	}
	if messages := errorsOf(a); len(messages) > 0 {
		t.Fatalf("guide runtime errors: %v", messages)
	}
}
