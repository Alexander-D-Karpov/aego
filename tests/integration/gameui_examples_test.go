package integration

import (
	"os"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
)

func exampleKey(app *run.App, k raw.Scancode) {
	for _, event := range []platform.EventKind{platform.EvKeyDown, platform.EvKeyUp} {
		app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: event, Key: raw.KeyEvent{Scan: k}})
		app.Engine.Step(app.Driver())
	}
}

func waitForQuickSave(t *testing.T, app *run.App) {
	t.Helper()
	// F9 checks the published slot. Advancing simulation ticks cannot guarantee the worker has committed it.
	saves := savegame.Of(app.Engine.MainWorld())
	deadline := time.Now().Add(5 * time.Second)
	for !saves.Exists("quick") {
		if time.Now().After(deadline) {
			t.Fatal("F5 did not publish the quick save within 5 seconds")
		}
		time.Sleep(time.Millisecond)
	}
}

func hudElement(t *testing.T, app *run.App, name string, suffix string) gameui.ElementInfo {
	t.Helper()
	host := gameui.Of(app.Engine.MainWorld())
	root := app.Scene.Find(app.Scene.Root(), name)
	if err := host.ScreenError(root); err != nil {
		t.Fatal(err)
	}
	for _, el := range host.Elements(root) {
		if strings.HasSuffix(el.Element.String(), suffix) {
			if el.Invalid {
				t.Fatal(el.Name, el.Issue)
			}
			return el
		}
	}
	t.Fatalf("missing %s element %s", name, suffix)
	return gameui.ElementInfo{}
}

func TestGameUIPlatformerLegacySave(t *testing.T) {
	const fixture = "testdata/platformer-0.13"
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	pf := openPlatformer(t)
	pf.app.Engine.SetService(persistence.StoreID, save.NewStore(root))
	pf.step(30)
	settings := pf.app.Settings
	data, err := os.ReadFile(root + "/music.profile")
	if err != nil {
		t.Fatal(err)
	}
	if err := settings.LoadProfile(data, "old"); err != nil {
		t.Fatal(err)
	}
	if v := settings.Value(settings.Key("audio.bus.music.volume")).F; v != 0.375 {
		t.Fatalf("music = %g", v)
	}
	before := pf.app.Scene
	if err := savegame.Of(pf.app.Engine.MainWorld()).Load("demo"); err != nil {
		t.Fatal(err)
	}
	pf.step(3)
	sc := pf.app.Scene
	player := sc.Find(sc.Root(), "Player")
	if before == sc || sc.Local(player).Position.X != -2 {
		t.Fatal("player position was not restored")
	}
	if hudElement(t, pf.app, "Player", "1008").Text != "" {
		t.Fatal("legacy save started a briefing away from the scout")
	}
	if hp := hudElement(t, pf.app, "Player", "1002").Value; hp != 2 {
		t.Fatalf("old health = %g", hp)
	}
	if count := hudElement(t, pf.app, "Player", "1003").Text; count != "1 foe down" {
		t.Fatalf("old score = %q", count)
	}
	pf.noFaults(t)
}

func TestGameUIPlatformerPauseReplay(t *testing.T) {
	for _, version := range []string{"1", "2", "3"} {
		t.Run("aeinput"+version, func(t *testing.T) {
			pf := openPlatformer(t)
			pf.step(5)
			w := pf.app.Engine.MainWorld()
			reader := actions.Of(w)
			record := "aeinput " + version + "\nproject platformer\nseed 42\nfixedHz 60\nplayers 1\nactions Jump Pause\nframes 10\n" +
				"s 2 1 3 3f800000 0\ns 3 1 4 0 0\ns 7 1 3 3f800000 0\ns 8 1 4 0 0\n"
			if _, err := reader.Replay([]byte(record)); err != nil {
				t.Fatal(err)
			}
			pf.step(2)
			legacy := version != "3"
			if hudElement(t, pf.app, "Player", "1012").Focus[0] != legacy || w.Time.Paused() != legacy {
				t.Fatal("Pause must only open the menu in pre-command recordings")
			}
			tick := w.Time.Tick()
			pf.step(4)
			if (tick == w.Time.Tick()) != legacy {
				t.Fatal("unexpected simulation time while playing menu frames")
			}
			pf.step(4)
			if w.Time.Paused() || w.Time.Tick() <= tick || gameui.Of(w).ModalOpen() {
				t.Fatal("second Pause did not restore gameplay")
			}
			pf.noFaults(t)
		})
	}
}

func TestGameUIPlatformerEmbeddedHUD(t *testing.T) {
	pf := openPlatformer(t)
	host := gameui.Of(pf.app.Engine.MainWorld())
	player := pf.app.Scene.Find(pf.app.Scene.Root(), "Player")
	for _, lang := range []string{"en", "ru"} {
		if err := host.SetLanguage(lang); err != nil {
			t.Fatal(err)
		}
		pf.step(5)
		for _, width := range []int{566, 356, 288} {
			host.BeginInput(inputactions.Surface{Width: width, Height: width * 9 / 16, Density: 1, SafeInsets: [4]float32{0, 48, 0, 0}})
			scale := float32(width) / host.Inspect(player).Canvas.W
			for _, id := range []string{"1003", "1006"} {
				el := hudElement(t, pf.app, "Player", id)
				if px := el.Style.FontSize * scale; !el.Visible || el.Text == "" || px < 15 {
					t.Errorf("%s %d %s %q at %.1f px", lang, width, el.Name, el.Text, px)
				}
			}
			for _, issue := range host.AuditText(player) {
				if issue.Reason == "overflow" {
					t.Errorf("%s %d %+v", lang, width, issue)
				}
			}
		}
	}
}

func TestGameUIPlatformer(t *testing.T) {
	pf := openPlatformer(t)
	pf.app.Engine.SetService(persistence.StoreID, save.NewStore(t.TempDir()))
	pf.step(40)
	w := pf.app.Engine.MainWorld()
	host := gameui.Of(w)
	get := func(id string) gameui.ElementInfo { t.Helper(); return hudElement(t, pf.app, "Player", id) }
	tap := func(key raw.Scancode) { exampleKey(pf.app, key); pf.noFaults(t) }
	if v := get("1003"); !v.Visible || v.Text != "0 foes down" {
		t.Fatalf("counter %q visible %v", v.Text, v.Visible)
	}
	if v := get("1006"); !strings.HasSuffix(v.Text, " Jump") {
		t.Fatal(v.Text)
	}
	tap(raw.KeyEscape)
	if !get("1012").Focus[0] || w.Time.PauseCount() != 1 {
		t.Fatal("pause did not focus Resume", w.Time.PauseCount())
	}
	tick := w.Time.Tick()
	tap(raw.KeyDown)
	tap(raw.KeyEnter)
	if !host.PreferencesOpen() {
		t.Fatal("settings not available through menu")
	}
	tap(raw.KeyEscape)
	if host.PreferencesOpen() || !get("1013").Focus[0] || tick != w.Time.Tick() {
		t.Fatal("nested settings did not restore focus and pause")
	}
	tap(raw.KeyEscape)
	if w.Time.PauseCount() != 0 || get("1010").Visible {
		t.Fatal("pause did not close")
	}
	tap(raw.KeyF10)
	if !host.PreferencesOpen() {
		t.Fatal("F10 did not open bindings")
	}
	tap(raw.KeyF10)
	if host.PreferencesOpen() || w.Time.PauseCount() != 0 {
		t.Fatal("F10 left pause owner")
	}
	hp := get("1002").Value
	tap(raw.KeyF5)
	pf.step(3)
	pf.hitPlayer(t)
	pf.step(2)
	if get("1002").Value != hp-1 || get("1007").Text != "Hit!" {
		t.Fatal("damage", hp, get("1002").Value, get("1007").Text)
	}
	pf.health().Kill(pf.enemy)
	pf.step(3)
	if get("1002").Value != 0 {
		t.Fatal("HUD still shows health after death")
	}
	pf.step(45)
	if get("1002").Value != hp {
		t.Fatal("respawn did not restore health")
	}
	waitForQuickSave(t, pf.app)
	before := pf.app.Scene
	tap(raw.KeyF9)
	for i := 0; i < 120 && pf.app.Scene == before; i++ {
		pf.step(1)
	}
	pf.step(3)
	if pf.app.Scene == before || get("1002").Value != hp || get("1007").Text != "Quick save loaded" {
		t.Fatal("load", pf.app.Scene == before, get("1002").Value, get("1007").Text)
	}
	pf.noFaults(t)
}

func TestPlatformerScout(t *testing.T) {
	pf := openPlatformer(t)
	app := pf.app
	app.Engine.SetService(persistence.StoreID, save.NewStore(t.TempDir()))
	tap := func(k raw.Scancode) { exampleKey(app, k); pf.noFaults(t) }
	player := func() float32 {
		return app.Scene.Local(app.Scene.Find(app.Scene.Root(), "Player")).Position.X
	}
	zoom := func() float32 {
		t.Helper()
		c := camera.Of(app.Engine.MainWorld())
		v, ok := c.View("")
		if !ok {
			t.Fatal("missing camera view")
		}
		return c.Adjust(app.Scene.Find(app.Scene.Root(), "Camera"), v).Camera.Zoom
	}
	check := func(text string, want float32) {
		t.Helper()
		pf.noFaults(t)
		caption := hudElement(t, app, "Player", "1008").Text
		if !strings.HasSuffix(caption, text) || zoom() != want {
			t.Fatalf("caption %q, zoom %g, want %q at %g", caption, zoom(), text, want)
		}
	}
	const prompt = "Talk to Scout"
	const line = "The violet gate leads to the foundry."
	pf.step(40)
	check(prompt, 36)
	tap(raw.KeyE)
	pf.step(29)
	check(line, 56)
	start := player()
	pf.hold(raw.KeyD, true)
	pf.step(10)
	pf.hold(raw.KeyD, false)
	if player() != start {
		t.Fatal("moved during briefing")
	}
	tap(raw.KeyEscape)
	pf.step(160)
	check(line, 56)
	tap(raw.KeyEscape)
	tap(raw.KeyF5)
	pf.step(165)
	check(prompt, 36)
	tap(raw.KeyE)
	pf.step(30)
	check(line, 56)
	pf.health().Kill(pf.enemy)
	pf.step(4)
	check("", 36)
	if hudElement(t, app, "Player", "1008").Text != "" {
		t.Fatal("subtitle stayed visible after death")
	}
	pf.step(50)
	check(prompt, 36)
	waitForQuickSave(t, app)
	before := app.Scene
	tap(raw.KeyF9)
	pf.step(10)
	if app.Scene == before {
		t.Fatal("quick load did not restore the encounter")
	}
	check(line, 56)
	tap(raw.KeyE)
	pf.step(4)
	check(prompt, 36)
	pf.hold(raw.KeyD, true)
	pf.step(20)
	pf.hold(raw.KeyD, false)
	pf.noFaults(t)
	if player() <= start+0.5 {
		t.Fatal("movement not restored")
	}
}

func TestGameUITopdown(t *testing.T) {
	td := openTopdown(t)
	td.step()
	td.step()
	get := func() string { return hudElement(t, td.app, "Hud", "1003").Text }
	if get() != "Find all four coins" {
		t.Fatal("missing objective", get())
	}
	exampleKey(td.app, raw.KeyM)
	if get() != "" {
		t.Fatal("objective still visible", get())
	}
	if err := gameui.Of(td.app.Engine.MainWorld()).SetLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	exampleKey(td.app, raw.KeyM)
	if get() != "Соберите четыре монеты" {
		t.Fatal("objective", get())
	}
}
