package integration

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame/save"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestTopdownRadio(t *testing.T) {
	td := openTopdown(t)
	app := td.app
	e := app.Engine
	e.SetService(persistence.StoreID, save.NewStore(t.TempDir()))
	mx := audio.ModuleOf(e).Mixer()
	bus, ok := mx.Bus("music")
	if !ok {
		t.Fatal("missing music bus")
	}
	report, err := ids.ParseAssetID("15e20000000000000000000000000004")
	if err != nil {
		t.Fatal(err)
	}
	step := func(n int) {
		t.Helper()
		for range n {
			td.step()
		}
		if f := app.Scripts.Faults(); len(f) > 0 {
			t.Fatalf("%s %s", f[0].Type, f[0].Fault.Message)
		}
	}
	area := func(name string, move bool, section string, send float32) {
		t.Helper()
		sc := app.Scene
		h := sc.Find(sc.Root(), name+" area")
		hero := sc.Find(sc.Root(), "Hero")
		if move {
			sc.SetPosition(hero, sc.WorldPosition(h))
		}
		step(56)
		s := audio.Of(e.MainWorld())
		if z := s.Zone(h); !z.Winner || z.Send < send-.01 || z.Send > send+.01 || s.ListenerNode() != hero {
			t.Fatalf("%s listener %v position %v zone %+v", name, s.Listener(), sc.WorldPosition(hero), z)
		}
		if st := s.MusicStatus(); st.Section != section || st.Next != "" {
			t.Fatalf("%s music %+v, expected %s", name, st, section)
		}
		if got := mx.Stats(bus); got.Voices != 1 || got.Peak[0] <= 0 {
			t.Fatalf("%s music meter %+v", name, got)
		}
	}
	radio := func(phase dialogue.Phase, suffix string) {
		t.Helper()
		o, ok := narrative.Of(e.MainWorld()).Observe(report, 0)
		if (phase != "" && (!ok || o.Owner != "Survey drone" || o.State.Phase != phase)) || (phase == "" && ok) {
			t.Fatalf("radio owner %s, phase %s, want %s", o.Owner, o.State.Phase, phase)
		}
		if got := hudElement(t, app, "Hud", "1004").Text; !strings.HasSuffix(got, suffix) || (suffix == "" && got != "") {
			t.Fatalf("radio text %q, want %q", got, suffix)
		}
	}
	tap := func(k raw.Scancode) { t.Helper(); exampleKey(app, k); step(3) }
	const line = "Copper west of the relay."
	area("west_cache", false, "cache", .32)
	area("north_relay", true, "relay", .66)
	radio("", "Call survey drone")
	tap(raw.KeyE)
	radio(dialogue.Line, line)
	tap(raw.KeyF5)
	area("east_cache", true, "cache", .32)
	radio("", "")
	waitForQuickSave(t, app)
	before := app.Scene
	tap(raw.KeyF9)
	if before == app.Scene {
		t.Fatal("quick load did not replace the scene")
	}
	area("north_relay", false, "relay", .66)
	radio(dialogue.Line, line)
	area("east_relay", true, "relay", .66)
	radio("", "")
	area("north_relay", true, "relay", .66)
	tap(raw.KeyE)
	radio(dialogue.Line, line)
	tap(raw.KeyE)
	radio(dialogue.End, "Call survey drone")
	area("west_cache", true, "cache", .32)
	radio("", "")
}
