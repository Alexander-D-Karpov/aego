//go:build aego_gltest

package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/edit"
	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

func TestGameUIOutputLifetimeGL(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	root := copyExample(t, "ui-coop")
	config := filepath.Join(root, "project.aego")
	b, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(config, bytes.Replace(b, []byte("players=2"), []byte("players=4"), 1), 0644); err != nil {
		t.Fatal(err)
	}
	const panel = `ui version=1 {
		root=node("14900000000000000000000000000010")
		size=[400,400] domain="station"
		panel "Frame" version=1 id=node("14900000000000000000000000000010") {
			children=[node("14900000000000000000000000000011")]
		}
		label "Pilot" version=1 id=node("14900000000000000000000000000011") {
			rect=[12,12,360,70] font=asset("14000000000000000000000000000052")
			fontSize=24 bindings=[{source=locale path="personal" target=text}]
		}
	}`
	if err = os.WriteFile(filepath.Join(root, "assets", "pilot.aeui"), []byte(panel), 0644); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(p, edit.Config{Hidden: true, NoWatch: true, Width: 960, Height: 600, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Engine.SetLockstep(true)
	advance := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal("editor stopped")
		}
	}
	advance()
	ed := s.App.Context()
	doc := ed.Docs.Find("scenes/main.aescene")
	if doc == nil {
		t.Fatal("scene missing")
	}
	space := s.App.Workspace()
	space.Show(workspace.Game)
	space.Focus(workspace.Game)
	pc := s.App.Play()
	g := ed.Renderer.Device().(gpu.ResourceReporter)
	var warm gpu.ResourceStats
	for cycle := 0; cycle <= 100; cycle++ {
		if err = pc.Start(doc); err != nil {
			t.Fatal(err)
		}
		w, sc := pc.World(), pc.Scene()
		h, in := gameui.Of(w), actions.Of(w)
		input := &raw.State{}
		w.Input = input
		step := func() { t.Helper(); advance(); input.BeginFrame() }
		step()
		if in.Players() != 4 || !in.StartLobby("pads") || !in.SetLayout("auto", lp.Viewports{}) {
			t.Fatal("four seats unavailable")
		}
		pilot, ok := scene.Get[gameui.UIRoot](sc, sc.Find(sc.Find(sc.Root(), "Relay deck"), "Pilot 1"))
		if !ok {
			t.Fatal("pilot missing")
		}
		screen := *pilot
		screen.Visible = true
		var pilots [4]scene.NodeHandle
		for i := range pilots {
			node := sc.Create(sc.Root(), "instrument")
			screen.Player = int32(i)
			*scene.Add[gameui.UIRoot](sc, node) = screen
			pilots[i] = node
		}
		sc.Flush()
		var fonts, pages uint64
		for _, n := range []int{2, 4} {
			for id := uint32(n - 1); id <= uint32(n); id++ {
				input.ApplyPadAdded(id, "test")
				input.ApplyPadButton(id, raw.PadStart, true)
			}
			step()
			for id := uint32(n - 1); id <= uint32(n); id++ {
				input.ApplyPadButton(id, raw.PadStart, false)
			}
			step()
			if !in.Seat(n - 1).Connected() {
				t.Fatal("seat missing", n, in.Seat(n-1))
			}
			h.Measure(true)
			for _, lang := range []string{"ru", "en"} {
				start := time.Now()
				if err = h.SetLanguage(lang); err != nil {
					t.Fatal(err)
				}
				step()
				d := time.Since(start)
				p := h.Profile()
				if p.FontBytes == 0 || p.Pages == 0 || p.Issues != 0 {
					t.Fatalf("font loading: %+v", p)
				}
				if n == 2 && lang == "en" {
					fonts, pages = p.FontBytes, p.Pages
				}
				if n == 4 && (p.FontBytes != fonts || p.Pages != pages) {
					t.Fatal("additional seats duplicated fonts or atlas pages", p.FontBytes, p.Pages)
				}
				if p.Timing.Shared.Draws == 0 {
					t.Fatal("missing shared screen", p.Timing)
				}
				for i, out := range p.Timing.Players {
					if (out.Draws > 0) != (i < n) {
						t.Fatalf("%d seats: %+v", n, p.Timing)
					}
				}
				if cycle == 0 {
					t.Logf("%d seats %s %s font %d atlas %d %+v", n, lang, d, p.FontBytes, p.PageBytes, p.Timing)
				}
			}
			h.Measure(false)
		}
		el := h.Elements(pilots[0])
		if len(el) != 2 || h.Listen(pilots[0], el[1].Placement, gameui.Commit, gameui.AtTarget, func(*gameui.UIEvent) {}) == nil {
			t.Fatal("listener was not attached")
		}
		input.ApplyPadRemoved(1)
		step()
		if in.Seat(0).Status != lp.Reserved {
			t.Fatal("unplug did not reserve seat")
		}
		input.ApplyPadAdded(1, "test")
		for range 2 {
			input.ApplyPadButton(1, raw.PadStart, true)
			step()
			input.ApplyPadButton(1, raw.PadStart, false)
			step()
		}
		if !in.Seat(0).Connected() {
			t.Fatal("no reconnect")
		}
		pc.Stop()
		for range 5 {
			advance()
		}
		if pc.World() != nil || pc.Scene() != nil || doc.Dirty() || h.Profile() != (gameui.Profile{}) {
			t.Fatal("session survived Stop", cycle, h.Profile())
		}
		now := g.ResourceStats()
		if cycle == 0 {
			warm = now
		}
		if now.Buffers > warm.Buffers || now.Textures > warm.Textures || now.TextureStorageBytes > warm.TextureStorageBytes || now.Framebuffers > warm.Framebuffers || now.Samplers > warm.Samplers || now.Shaders > warm.Shaders || now.Pipelines > warm.Pipelines || now.PendingCompiles != 0 {
			t.Fatalf("cycle %d warm %+v live %+v", cycle, warm, now)
		}
		if cycle%25 == 0 {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			t.Logf("after %d cycles heap %d GPU %+v", cycle, m.HeapAlloc, now)
		}
	}
}
