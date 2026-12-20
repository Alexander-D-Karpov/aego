//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"aego/contracts/persistence"
	"aego/core/log"
	"aego/editor/core/workspace"
	"aego/modules/gameui"
	"aego/platform/sdl"
	"aego/project"
	"aego/save"
)

func TestDialogueGraphAndChoicesNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	for _, name := range []string{"assets", "scripts", "scenes"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join("../../examples/last-signal", name))); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("../../examples/last-signal/project.aego")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "project.aego"), data, 0644); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	const level = "scenes/main.aescene"
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1440, Height: 860, Logger: log.Nop(), OpenPath: level})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	store := save.NewMemoryStore()
	s.Engine.SetService(persistence.StoreID, store)
	frame := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal("stopped", s.Engine.Err())
		}
	}
	shot := func(name string) {
		t.Helper()
		var img *image.RGBA
		var fail error
		s.Engine.CaptureFrame(func(m *image.RGBA, e error) { img, fail = m, e })
		frame()
		if fail != nil || img == nil || img.Bounds().Empty() {
			t.Fatal(name, fail)
		}
		if dir := os.Getenv("AEGO_SCREEN_SHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "dialogue-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, img); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range 5 {
		frame()
	}
	ed := s.App.Context()
	scene := ed.Docs.Find(level)
	id, ok := s.Pipeline.Lookup("assets/operator.aedialogue")
	if !ok || scene == nil {
		t.Fatal("missing level or graph")
	}
	tab, err := ed.OpenAsset(id)
	if err != nil || tab.Source == nil {
		t.Fatal("graph", err)
	}
	for range 3 {
		frame()
	}
	shot("graph")
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	pc := s.App.Play()
	if err = pc.Start(scene); err != nil {
		t.Fatal(err)
	}
	ws := s.App.Workspace()
	ws.Show(workspace.Game)
	ws.Focus(workspace.Game)
	for range 5 {
		frame()
	}
	pointer := func(x, y float32) {
		t.Helper()
		for _, ev := range []int{0, 1, 2} {
			if !sdl.TestPointerEvent(x, y, ev) {
				t.Fatal("SDL rejected pointer event")
			}
			frame()
		}
	}
	panel, ok := ws.Tree.PanelRect(workspace.Game)
	if !ok {
		t.Fatal("game viewport")
	}
	pointer(panel.X+panel.W*.7, panel.Y+panel.H*.5)
	if !pc.Captured() {
		t.Fatal("game focus")
	}
	wait := func(action, text string) gameui.ElementInfo {
		t.Helper()
		var items []gameui.ElementInfo
		for range 32 {
			sc := pc.Scene()
			h := gameui.Of(pc.World())
			items = h.Elements(sc.Find(sc.Root(), "Receiver"))
			for _, item := range items {
				if item.Visible && item.Action == action && (text == "" || item.Text == text) && (action == "" || item.Interactive && item.Enabled) {
					return item
				}
			}
			frame()
		}
		for _, item := range items {
			if item.Visible {
				t.Log(item.Action, item.Text, item.Enabled, item.Issue)
			}
		}
		t.Fatalf("missing %q %q", action, text)
		return gameui.ElementInfo{}
	}
	click := func(action string) {
		t.Helper()
		item := wait(action, "")
		pt, e := gameui.Of(pc.World()).ClickPoint(gameui.Address{Element: item.Element.String()})
		if e != nil {
			t.Fatal(e)
		}
		view := gameui.Of(pc.World()).InputSize()
		r, ok := ws.Tree.PanelRect(workspace.Game)
		if !ok || view.X <= 0 || view.Y <= 0 {
			t.Fatal("missing game view")
		}
		pointer(r.X+pt.X*r.W/view.X, r.Y+pt.Y*r.H/view.Y)
	}
	if wait("language", "").Text == "EN" {
		click("language")
	}
	wait("call", "Answer")
	click("call")
	wait("call", "Continue")
	click("call")
	wait("first", "I’ll do it")
	wait("second", "Not yet")
	shot("choice")
	click("language")
	wait("first", "Беру на себя")
	shot("choice-ru")
	click("language")
	wait("first", "I’ll do it")
	click("save")
	wait("load", "Load")
	if !store.Exists("receiver") {
		t.Fatal("missing slot")
	}
	click("second")
	wait("call", "Call back")
	old := pc.Scene()
	click("load")
	wait("first", "I’ll do it")
	if pc.Scene() == old {
		t.Fatal("load did not replace scene")
	}
	click("first")
	wait("", "I marked relays A and B on your panel.")
	shot("received")
	pc.Stop()
	frame()
	if scene.Dirty() {
		t.Fatal("Play dirtied the level")
	}
}
