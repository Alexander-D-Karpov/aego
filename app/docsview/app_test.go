//go:build aego_editor

package docsview

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/docs"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
)

func newHeadless(t *testing.T) *App {
	t.Helper()
	a, err := New(Options{Headless: true, FrameTime: 1.0 / 60})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// The component example has its own controlled setup; the guide must retain its original falling-crate example and its collision-triggered shake.
func TestCameraShakeGuideStillUsesFallingCrate(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("camera/shake")
	if !ok || !strings.Contains(e.Try, `script "game.demo.Drop"`) || !strings.Contains(e.TryScript, "func OnCollisionEnter") {
		t.Fatal("the camera guide lost its falling-crate scene or collision script")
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
	var maxTrauma float32
	for range 400 {
		if err := a.Step(1); err != nil {
			t.Fatal(err)
		}
		if s := camera.Of(a.session.Controller().World()); s != nil {
			maxTrauma = max(maxTrauma, s.Trauma(""))
		}
	}
	if maxTrauma < 0.1 {
		t.Fatalf("the falling crate never triggered a camera shake: max trauma %g", maxTrauma)
	}
	if messages := errorsOf(a); len(messages) > 0 {
		t.Fatalf("guide runtime errors: %v", messages)
	}
}

func tries(t *testing.T) []docs.Entry {
	t.Helper()
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	out := p.TryScenes()
	if len(out) < 10 {
		t.Fatalf("only %d try scenes; does the module embed res/docs/try?", len(out))
	}
	return out
}

type warningCheck struct {
	message string
	seen    bool
}

func (w *warningCheck) accept(line Line) bool {
	if w == nil || w.message == "" || !line.Warning || line.Text != w.message {
		return false
	}
	w.seen = true
	return true
}
func errorsOf(a *App) []string { return errorsExcept(a, nil) }
func errorsExcept(a *App, w *warningCheck) []string {
	var out []string
	for _, l := range a.lines {
		if l.Error && !w.accept(l) {
			out = append(out, l.Text)
		}
	}
	a.lines = nil
	return out
}

func TestTryScenesRun(t *testing.T) {
	a := newHeadless(t)
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tries(t) {
		var code string
		if e.TryScript != "" {
			if code, err = p.TryCode(e.TryScript); err != nil {
				t.Fatalf("%s: %v", e.ID, err)
			}
		}
		req, _ := json.Marshal(map[string]any{"scene": e.Try, "select": e.TrySelect, "code": code, "prefabs": e.TryPrefabs, "artifacts": e.TryArtifacts})
		if r := a.Call("load", req); r.Error != "" {
			t.Fatalf("%s: %s", e.ID, r.Error)
		}
		if err := a.Step(400); err != nil {
			t.Fatalf("%s: %v", e.ID, err)
		}
		st := a.session.State()
		if !st.Running || st.Frames < 30 {
			t.Fatalf("%s: %+v", e.ID, st)
		}
		if len(a.session.Selected()) != 1 {
			t.Fatalf("%s: nothing selected", e.ID)
		}
		for _, msg := range errorsOf(a) {
			t.Errorf("%s: %s", e.ID, msg)
		}
	}
}

// At high render frame rates there may be several Update calls before the first physics tick.
func TestCameraFollowTryWaitsForPhysicsAtHighFrameRate(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := p.Docs().Get("camera.CameraFollow2D")
	if !ok || entry.Try == "" || entry.TryScript == "" {
		t.Fatal("CameraFollow2D Try scene or script is missing")
	}
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Headless: true, FrameTime: 0.001})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	request, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "code": code, "prefabs": entry.TryPrefabs, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("load", request); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	world := a.session.Controller().World()
	if world == nil || world.Time.Tick() != 0 {
		t.Fatal("expected several render frames before the first physics step")
	}
	if messages := errorsOf(a); len(messages) != 0 {
		t.Fatalf("before physics: %v", messages)
	}
	if err := a.Step(100); err != nil {
		t.Fatal(err)
	}
	if world.Time.Tick() < 2 {
		t.Fatal("physics did not advance")
	}
	if messages := errorsOf(a); len(messages) != 0 {
		t.Fatalf("after physics: %v", messages)
	}
	sc := a.session.Controller().Scene()
	if sc == nil {
		t.Fatal("the Try scene stopped before the teleport")
	}
	ball := sc.Find(sc.Root(), "Runner")
	if ball.IsZero() || math.Abs(float64(sc.Local(ball).Position.X)-float64(world.Time.Tick())*0.1) > 0.01 {
		t.Fatal("the runner did not advance with the fixed clock")
	}
}

// A slow frame can contain several fixed updates. The camera must observe the starting pose before the teleport so changing SnapDistance remains visible.
func TestCameraFollowTrySnapsWithSeveralPhysicsStepsPerFrame(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := p.Docs().Get("camera.CameraFollow2D")
	if !ok || entry.Try == "" || entry.TryScript == "" {
		t.Fatal("CameraFollow2D Try scene or script is missing")
	}
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Headless: true, FrameTime: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	request, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "code": code, "prefabs": entry.TryPrefabs, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("load", request); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	// The contract always begins from Reset, after the first engine frame.
	if err := a.Step(4); err != nil {
		t.Fatal(err)
	}
	if err := a.session.Reset(); err != nil {
		t.Fatal(err)
	}
	position := func() float32 {
		t.Helper()
		if err := a.Step(2); err != nil {
			t.Fatal(err)
		}
		a.session.Controller().SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 500, Y: 440})
		backend := a.e.Platform().(*headless.Platform)
		key := input.KeyEvent{Scan: input.KeyT}
		backend.Push(platform.Event{Kind: platform.EvKeyDown, Key: key})
		if err := a.Step(1); err != nil {
			t.Fatal(err)
		}
		backend.Push(platform.Event{Kind: platform.EvKeyUp, Key: key})
		if err := a.Step(1); err != nil {
			t.Fatal(err)
		}
		if messages := errorsOf(a); len(messages) != 0 {
			t.Fatalf("Try runtime: %v", messages)
		}
		world := a.session.Controller().World()
		if world == nil || world.Time.Tick() <= world.Time.Frame() {
			t.Fatal("expected more physics steps than rendered frames")
		}
		views := a.session.Controller().Views()
		if len(views) != 2 {
			t.Fatalf("expected follow and overview cameras, got %d", len(views))
		}
		return views[0].Camera.Position.X
	}
	before := position()
	if err := a.session.Set("camera.CameraFollow2D", "SnapDistance", 1); err != nil {
		t.Fatal(err)
	}
	after := position()
	if math.Abs(float64(after-before)) < 4 {
		t.Fatalf("camera did not visibly snap to the teleported target: before=%g after=%g", before, after)
	}
	if err := a.session.Reset(); err != nil {
		t.Fatal(err)
	}
	reset := position()
	if math.Abs(float64(reset-before)) > 0.01 {
		t.Fatalf("Reset did not restore the camera: before=%g reset=%g", before, reset)
	}
}

func TestEditRestartsUndoReset(t *testing.T) {
	a := newHeadless(t)
	var body docs.Entry
	for _, e := range tries(t) {
		if e.ID == "physics.Body2D" {
			body = e
		}
	}
	if body.Try == "" {
		t.Fatal("physics.Body2D has no try scene")
	}
	s := a.session
	if err := s.Load([]byte(body.Try), body.TrySelect); err != nil {
		t.Fatal(err)
	}
	a.Step(10)
	if err := s.Set("physics.BoxCollider2D", "restitution", 0.75); err != nil {
		t.Fatal(err)
	}
	if snapshot := a.Call("text", nil); snapshot.Error != "" || !strings.Contains(snapshot.Text, "restitution=0.75") {
		t.Fatal("download immediately after a committed Inspector edit returned a stale scene")
	}
	a.Step(2)
	if !strings.Contains(string(s.Text()), "restitution=0.75") {
		t.Fatalf("the scene text did not follow the edit:\n%s", s.Text())
	}
	if st := s.State(); st.Restarts != 1 || !st.CanUndo || !st.Running {
		t.Fatalf("after edit %+v", st)
	}
	if err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	a.Step(2)
	if strings.Contains(string(s.Text()), "restitution=0.75") {
		t.Fatal("undo kept the edit")
	}
	if err := s.Reset(); err != nil {
		t.Fatal(err)
	}
	a.Step(2)
	if st := s.State(); st.CanUndo || st.Restarts != 0 && st.Restarts != 2 {
		t.Fatalf("after reset %+v", st)
	}
}

// The site's theme switch reaches the Try it view (D345).
func TestThemeCall(t *testing.T) {
	a := newHeadless(t)
	if a.ui == nil {
		t.Skip("no UI in headless mode")
	}
	if r := a.Call("theme", []byte(`{"theme":"light"}`)); r.Error != "" || a.ui.Theme.Dark {
		t.Fatalf("theme light: %q, dark %v", r.Error, a.ui.Theme.Dark)
	}
	if a.Call("theme", []byte(`{"theme":"dark"}`)); !a.ui.Theme.Dark {
		t.Fatal("theme dark left the light theme on")
	}
}

// The page language reaches the Try it view (D348).
func TestLangCall(t *testing.T) {
	a := newHeadless(t)
	t.Cleanup(func() { i18n.Default().SetLanguage(i18n.English) })
	if r := a.Call("lang", []byte(`{"lang":"ru"}`)); r.Error != "" || i18n.Default().Language() != i18n.Russian {
		t.Fatalf("lang ru: %q, language %q", r.Error, i18n.Default().Language())
	}
	if got := i18n.Tr("editor.menu.file", "File"); got == "File" {
		t.Fatal("the editor texts stay English after lang ru")
	}
}

func TestUnloadDropsTryWorldAndRestartsSameScene(t *testing.T) {
	a := newHeadless(t)
	const load = `{"scene":"scene version=1 { node \"00000000000000000000000000000042\" name=\"Target\" {} }","select":"Target"}`
	for range 2 {
		if result := a.Call("load", []byte(load)); result.Error != "" {
			t.Fatal(result.Error)
		}
		world := a.session.Controller().World()
		if world == nil || len(a.session.Selected()) != 1 {
			t.Fatal("scene or selection did not load")
		}
		if result := a.Call("unload", nil); result.Error != "" {
			t.Fatal(result.Error)
		}
		state := a.session.State()
		if state.Loaded || state.Running || state.CanUndo || a.session.Controller().World() != nil || len(a.session.Selected()) != 0 || a.events.world != nil || a.loader.Index().Len() != 0 {
			t.Fatalf("unloaded Try retained its document, resources or world: %+v", state)
		}
		if result := a.Call("reset", nil); result.Error == "" {
			t.Fatal("Reset resurrected the unloaded document")
		}
	}
}

func stationTry(t *testing.T) *App {
	t.Helper()
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := p.Docs().Get("gameui.UIRoot")
	if !ok {
		t.Fatal("missing example")
	}
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	req, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "code": code, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	if x := a.Call("load", req); x.Error != "" {
		t.Fatal(x.Error)
	}
	return a
}

func stationKeys(t *testing.T, a *App) func(input.Scancode) {
	if err := a.Step(5); err != nil {
		t.Fatal(err)
	}
	backend := a.e.Platform().(*headless.Platform)
	return func(scan input.Scancode) {
		t.Helper()
		a.session.Controller().SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 500, Y: 440})
		k := input.KeyEvent{Scan: scan}
		for _, kind := range []platform.EventKind{platform.EvKeyDown, platform.EvKeyUp} {
			backend.Push(platform.Event{Kind: kind, Key: k})
			if err := a.Step(2); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestStationTryEmbeddedText(t *testing.T) {
	a := stationTry(t)
	tap := stationKeys(t, a)
	pc := a.session.Controller()
	sc := pc.Scene()
	node := sc.Find(sc.Root(), "Console")
	host := gameui.Of(pc.World())
	for _, lang := range []string{"en", "ru"} {
		if lang == "ru" {
			tap(input.KeyL)
		}
		for _, size := range [][2]int{{408, 530}, {356, 240}, {288, 240}} {
			host.BeginInput(inputactions.Surface{Width: size[0], Height: size[1], Density: 1})
			scale := float32(size[0]) / host.Inspect(node).Canvas.W
			labels := 0
			for _, v := range host.Elements(node) {
				if !v.Visible || v.Text == "" {
					continue
				}
				labels++
				if px := v.Style.FontSize * scale; px < 12 {
					t.Errorf("%s %v %s renders at %.1f px", lang, size, v.Name, px)
				}
			}
			if labels < 7 {
				t.Errorf("%s %v only %d labels visible", lang, size, labels)
			}
			for _, issue := range host.AuditText(node) {
				if issue.Reason == "overflow" || issue.Reason == "inaccessible" {
					t.Errorf("%s %v %+v", lang, size, issue)
				}
			}
		}
	}
}

func TestStationTryCallSign(t *testing.T) {
	a := stationTry(t)
	tap := stationKeys(t, a)
	pc := a.session.Controller()
	sc := pc.Scene()
	node := sc.Find(sc.Root(), "Console")
	field := func() gameui.ElementInfo {
		t.Helper()
		for _, e := range gameui.Of(pc.World()).Elements(node) {
			if e.Name == "Call sign" {
				return e
			}
		}
		t.Fatal("missing name field")
		return gameui.ElementInfo{}
	}
	tap(input.KeyI)
	tap(input.KeyEnter)
	tap(input.KeyUp)
	if !field().Focus[0] {
		t.Fatal("name not reachable from slot", field())
	}
	if !field().Editing {
		tap(input.KeyEnter)
	}
	ev := platform.Event{Kind: platform.EvTextInput}
	ev.TextN = uint8(copy(ev.Text[:], "РАДИО"))
	a.e.Platform().(*headless.Platform).Push(ev)
	if err := a.Step(2); err != nil {
		t.Fatal(err)
	}
	tap(input.KeyEnter)
	if f := field(); f.Editing || f.Text != "РАДИО" {
		t.Fatalf("call sign commit: %+v", f)
	}
	if _, err := a.observeValue(sc, node, gameui.NameRoot, "Screen.Text:Call sign"); err == nil {
		t.Fatal("field leaked to telemetry")
	}
	tap(input.KeyEscape)
	tap(input.KeyI)
	tap(input.KeyEnter)
	if f := field(); !f.Visible || f.Text != "РАДИО" {
		t.Fatalf("reopen: %+v", f)
	}
}

func TestStationTryPractice(t *testing.T) {
	a := stationTry(t)
	tap := stationKeys(t, a)
	check := func(counts map[string]int) {
		t.Helper()
		sc := a.session.Controller().Scene()
		for field, want := range counts {
			got, err := a.observeValue(sc, sc.Find(sc.Root(), "Console"), "gameui.UIRoot", field)
			if err != nil || got != want {
				t.Errorf("%s=%v, want %d (%v, %v)", field, got, want, err, errorsOf(a))
			}
		}
	}
	for _, key := range []input.Scancode{input.KeyC, input.KeyEnter, input.KeySpace, input.KeyJ, input.KeyK} {
		tap(key)
	}
	check(map[string]int{"Screen.Seats": 2, "Screen.FocusCount": 2, "Audio.Voices": 1})
	tap(input.KeyV)
	tap(input.KeyU)
	check(map[string]int{"Screen.Reserved": 1, "Screen.FocusCount": 1, "Audio.Voices": 1})
	tap(input.KeyJ)
	tap(input.KeyJ)
	tap(input.KeyK)
	check(map[string]int{"Screen.Seats": 2, "Screen.Reserved": 0, "Screen.FocusCount": 2, "Audio.Voices": 1})
}

func TestStationTryProfileLifecycle(t *testing.T) {
	a := stationTry(t)
	var err error
	for range 2 {
		if err = a.Step(5); err != nil {
			t.Fatal(err)
		}
		w := a.session.Controller().World()
		view, ok := engine.ServiceOf[inputactions.SettingsScreen](w, inputactions.RouterID)
		if !ok || view.PreferencesOpen() || !view.OpenPreferences() {
			t.Fatal("profile could not be mounted", errorsOf(a))
		}
		if err = a.Step(2); err != nil || !view.PreferencesOpen() {
			t.Fatal(err)
		}
		if err = a.session.Reset(); err != nil {
			t.Fatal(err)
		}
	}
}
