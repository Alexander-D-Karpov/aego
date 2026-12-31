package integration

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/settings"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
)

type station struct {
	app   *run.App
	scene *scene.Scene
	root  scene.NodeHandle
	world *engine.World
	field func(string) vm.Value
	t     *testing.T
	step  func(...platform.Event)
	get   func(uint64) gameui.ElementInfo
}

func startStation(t *testing.T) station {
	return stationAt(t, 60)
}
func stationAt(t *testing.T, fps int) station {
	return openStationAt(t, copyExample(t, "ui-coop"), fps)
}
func openStationAt(t *testing.T, dir string, fps int) station {
	app := openAtFrameRate(t, dir, fps)
	world := app.Engine.MainWorld()
	host := gameui.Of(world)
	input := actions.Of(world)
	root := app.Scene.Find(app.Scene.Root(), "Console")
	p := app.Engine.Platform().(*headless.Platform)
	step := func(events ...platform.Event) {
		t.Helper()
		for _, ev := range events {
			p.Push(ev)
		}
		if !app.Engine.Step(app.Driver()) {
			t.Fatal("step failed")
		}
		shown := root
		if u, _ := scene.Get[gameui.UIRoot](app.Scene, root); u != nil && !u.Visible {
			shown = app.Scene.Find(app.Scene.Root(), "Relay deck")
		}
		if err := host.ScreenError(shown); err != nil {
			t.Fatal(err)
		}
		if len(app.Scripts.Faults()) != 0 {
			t.Fatal("script error", app.Scripts.Faults())
		}
		if input.Pressed("Jump") || input.Held("Jump") || input.BufferedP(0, "Jump", 1) {
			t.Fatal("UI confirmation leaked to gameplay")
		}
	}
	step()
	return station{app: app, scene: app.Scene, root: root, t: t, step: step, world: world, field: func(key string) vm.Value {
		t.Helper()
		inst, ok := app.Scripts.InstanceOf(root, "station.demo.Console")
		if !ok {
			t.Fatal("console instance missing")
		}
		value, ok := app.Scripts.Field(inst, key)
		if !ok {
			t.Fatal("unknown field", key)
		}
		return value
	}, get: func(id uint64) gameui.ElementInfo {
		t.Helper()
		for _, x := range host.Elements(root) {
			if x.Element.Lo == id {
				return x
			}
		}
		t.Fatalf("unknown element %x", id)
		return gameui.ElementInfo{}
	}}
}

func (s station) pad(b raw.PadButton) {
	p := raw.PadEvent{ID: 64, Button: b}
	s.step(platform.Event{Kind: platform.EvPadButtonDown, Pad: p})
	s.step(platform.Event{Kind: platform.EvPadButtonUp, Pad: p})
}
func (s station) key(k raw.Scancode) {
	e := raw.KeyEvent{Scan: k}
	s.step(platform.Event{Kind: platform.EvKeyDown, Key: e})
	s.step(platform.Event{Kind: platform.EvKeyUp, Key: e})
}
func (s station) contact(id uint64, pointer int32, down, cancel bool) {
	s.t.Helper()
	x := s.get(id)
	if !x.Visible {
		s.t.Fatalf("%x is not visible", id)
	}
	kind := platform.EvMouseUp
	if down {
		kind = platform.EvMouseDown
	}
	s.step(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: x.Clip.Center().Scale(2), Button: raw.MouseLeft, PointerID: pointer, Touch: true, Cancelled: cancel}})
}
func (s station) tap(id uint64) { s.contact(id, 42, true, false); s.contact(id, 42, false, false) }
func TestGameUIScreenScriptEvent(t *testing.T) {
	for _, tc := range []struct {
		event             string
		actions, commands int64
	}{{"OnUICommand", 0, 1}, {"OnUIAction", 1, 0}, {"", 1, 1}} {
		t.Run("callback_"+tc.event, func(t *testing.T) {
			dir := copyExample(t, "ui-coop")
			field := ""
			if tc.event != "" {
				field = "scriptEvent=" + tc.event
			}
			patch(t, filepath.Join(dir, "assets/console.aeui"), "scriptEvent=OnUICommand", field)
			patch(t, filepath.Join(dir, "scripts/demo/console.aes"), "var presses int", `var presses int
    var actionCalls int
    func OnUIAction(action string, player int) {
        if action == "right" && player == 0 { actionCalls += 1 }
    }`)
			s := openStationAt(t, dir, 60)
			if got := s.get(4).ScriptEvent; got != tc.event {
				t.Fatal("inspector", got)
			}
			s.tap(4)
			s.step()
			s.step()
			a, c := s.field("actionCalls").Int(), s.field("presses").Int()
			if a != tc.actions || c != tc.commands {
				t.Fatalf("OnUIAction %d, OnUICommand %d, want %d and %d", a, c, tc.actions, tc.commands)
			}
		})
	}
}

func TestGameUIScreenControllerOnly(t *testing.T) {
	s := startStation(t)
	s.step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "fixture"}})
	s.pad(raw.PadDown)
	if !s.get(6).Focus[0] {
		t.Fatal("D-pad should reach settings")
	}
	s.pad(raw.PadA)
	if !s.get(9).Focus[0] || s.get(3).Interactive {
		t.Fatal("modal scope")
	}
	s.pad(raw.PadA)
	s.pad(raw.PadDown)
	s.pad(raw.PadA)
	if band := s.get(9); band.Open || band.Selection != "am" {
		t.Fatal("band", band)
	}
	s.pad(raw.PadRight)
	s.pad(raw.PadA)
	if s.get(0x10).Checked {
		t.Fatal("boost")
	}
	s.pad(raw.PadDown)
	s.pad(raw.PadRight)
	if got := s.get(0x12); got.Value != 45 {
		t.Fatal("power", got)
	}
	s.pad(raw.PadDown)
	s.pad(raw.PadDown)
	if !s.get(0x16).Focus[0] {
		t.Fatal("socket not selected")
	}
	s.pad(raw.PadLeft)
	s.pad(raw.PadA)
	s.pad(raw.PadRight)
	s.pad(raw.PadA)
	if s.get(0x15).Item != "" || s.get(0x16).Item != "Cell" {
		t.Fatal("controller transfer failed")
	}
	s.pad(raw.PadB)
	if s.get(7).Open || !s.get(6).Focus[0] {
		t.Fatal("return focus")
	}
}

func TestGameUIScreenTapCancelAndDrop(t *testing.T) {
	s := startStation(t)
	s.contact(6, 1, true, false)
	s.contact(6, 2, false, false)
	if s.get(7).Open || !s.get(6).Capture[0] {
		t.Fatal("second contact stole gesture")
	}
	s.contact(6, 1, false, true)
	if s.get(7).Open || s.get(6).Capture[0] {
		t.Fatal("cancel activated button")
	}
	s.contact(6, 1, true, false)
	s.step(platform.Event{Kind: platform.EvWindowFocusLost})
	if s.get(7).Open || s.get(6).Capture[0] {
		t.Fatal("blur activated button")
	}
	s.step(platform.Event{Kind: platform.EvWindowFocusGained})
	s.tap(6)
	s.tap(9)
	if !s.get(9).Open {
		t.Fatal("missing dropdown")
	}
	s.tap(0x10)
	if !s.get(0x10).Checked || s.get(9).Open {
		t.Fatal("outside click reached checkbox")
	}
	s.tap(0x10)
	if s.get(0x10).Checked {
		t.Fatal("touch toggle failed")
	}
	s.tap(0x15)
	s.tap(0x17)
	if s.get(0x15).Item != "Cell" || s.get(0x17).Item != "" {
		t.Fatal("invalid slot accepted")
	}
	s.tap(0x15)
	s.tap(0x16)
	if s.get(0x16).Item != "Cell" {
		t.Fatal("tap transfer failed")
	}
	s.contact(0x16, 4, true, false)
	s.contact(0x15, 4, false, false)
	if s.get(0x15).Item != "Cell" || s.get(0x16).Item != "" {
		t.Fatal("drag transfer failed")
	}
	s.contact(0x12, 4, true, false)
	s.step(platform.Event{Kind: platform.EvMouseUp, Mouse: raw.MouseEvent{PointerID: 4, Touch: true, Pos: mathx.Vec2{X: 1275, Y: 100}}})
	if s.get(0x12).Value != 100 {
		t.Fatal("captured endpoint")
	}
	s.tap(0x19)
	if !s.get(6).Focus[0] {
		t.Fatal("dialog did not close")
	}
}

func TestGameUIScreenEditByGrapheme(t *testing.T) {
	s := startStation(t)
	s.tap(6)
	s.tap(0x13)
	s.key(raw.KeyEnter)
	if !s.get(0x13).Invalid || !s.get(0x13).Editing {
		t.Fatal("invalid draft committed")
	}
	text := func(value string) {
		e := platform.Event{Kind: platform.EvTextInput}
		e.TextN = uint8(copy(e.Text[:], value))
		s.step(e)
	}
	text("A👩‍🚀é")
	s.key(raw.KeyBackspace)
	if got := s.get(0x13).Text; got != "A👩‍🚀" {
		t.Fatal(got)
	}
	s.key(raw.KeyBackspace)
	s.key(raw.KeyEnter)
	if x := s.get(0x13); x.Editing || x.Text != "A" {
		t.Fatal("commit", x)
	}
	s.tap(0x13)
	text("BC")
	s.key(raw.KeyEscape)
	if got := s.get(0x13).Text; got != "A" {
		t.Fatal("cancel", got)
	}
}

func TestGameUIScreenPauseCargoAndLiveFields(t *testing.T) {
	s := startStation(t)
	if x := s.get(0x20); x.Invalid || x.Value != 8 || s.get(0x21).Text != "HULL   8" {
		t.Fatalf("health binding %v, %v", x, s.get(0x21))
	}
	s.tap(4)
	s.step()
	if x := s.get(0x20); x.Value != 7 || s.get(0x21).Text != "HULL   7" || s.field("presses").Int() != 1 {
		t.Fatal("damage reflected as a command", x)
	}
	s.tap(6)
	if x := s.get(0x12); x.Invalid || x.Value != 40 {
		t.Fatal("script binding", x)
	}
	s.tap(0x12)
	s.step()
	if v := s.field("Power").Float(); v != 50 || s.field("presses").Int() != 2 {
		t.Fatal("slider commit", v, s.field("presses").Int())
	}
	s.tap(0x19)
	tm := s.world.Time
	tm.SetScale(.25)
	s.key(raw.KeyP)
	if !tm.Paused() || !s.get(0x23).Open || s.get(0x25).VisibleRows != 3 || s.get(0x25).Selection != "fuse" {
		t.Fatalf("bad menu %v", s.get(0x25))
	}
	paused := tm.Tick()
	for range 10 {
		s.step()
	}
	s.key(raw.KeyF10)
	if tm.PauseCount() != 2 {
		t.Fatal("F10 must nest", tm.PauseCount())
	}
	s.key(raw.KeyF10)
	if !tm.Paused() || tm.PauseCount() != 1 {
		t.Fatal("F10 cancelled cargo pause")
	}
	s.tap(0x26)
	s.tap(0x27)
	if tm.Tick() != paused || s.field("moves").Int() != 0 {
		t.Fatal("moved before fixed boundary")
	}
	s.tap(0x28)
	for range 6 {
		s.step()
	}
	if tm.Tick() != paused || !tm.Paused() {
		t.Fatal("overlay dismissed too early")
	}
	for range 20 {
		s.step()
	}
	if tm.Paused() || tm.Scale() != .25 || tm.Tick() <= paused || s.field("moves").Int() != 1 || s.get(0x27).Item != "Fuse" || s.get(0x26).Item != "" {
		t.Fatalf("transfer failed, tick %d, moves %d, panel %s", tm.Tick(), s.field("moves").Int(), s.get(0x27).Item)
	}
}

func TestGameUIScreenCommandReplay(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		t.Run(lang, func(t *testing.T) { checkStationReplay(t, lang) })
	}
}

func checkStationReplay(t *testing.T, lang string) {
	meta := actions.RecordMeta{Project: "ui-coop", Seed: 42, FixedHz: 60}
	type applied struct {
		tick, sequence uint64
		action, key    string
		player         int
		value          float32
	}
	var record []byte
	var want []applied
	var expected [32]byte
	for _, fps := range []int{60, 30, 60, 144} {
		live := record == nil
		t.Run(fmt.Sprintf("record=%t/%d", live, fps), func(t *testing.T) {
			s := stationAt(t, fps)
			host := gameui.Of(s.world)
			if err := host.SetLanguage(lang); err != nil {
				t.Fatal(err)
			}
			reader := actions.Of(s.world)
			tm := s.world.Time
			for n := 0; tm.Tick() < 2 && n < 8; n++ {
				s.step()
			}
			if tm.Tick() != 2 {
				t.Fatalf("initial tick %d", tm.Tick())
			}
			if host.Language() != lang || s.get(3).Text != map[string]string{"en": "Left", "ru": "Влево"}[lang] {
				t.Fatal("wrong UI language", host.Language(), s.get(3).Text)
			}
			var got []applied
			off := host.Listen(s.root, host.Elements(s.root)[0].Placement, gameui.Applied, gameui.Bubble, func(ev *gameui.UIEvent) {
				got = append(got, applied{ev.Tick, ev.Sequence, ev.Action, ev.Key, ev.Player, ev.Value})
			})
			if off == nil {
				t.Fatal("listen failed")
			}
			defer off()
			if !live {
				restore := stationSnapshot(t, s)
				s.tap(4)
				s.step()
				restore()
				got = nil
				if tm.Tick() != 2 || s.field("presses").Int() != 0 {
					t.Fatal("snapshot did not restore initial controls")
				}
			}
			if live {
				reader.Record(meta)
				s.tap(4)
				s.tap(6)
				s.tap(0x12)
				s.tap(0x15)
				s.tap(0x16)
				s.tap(0x19)
				s.key(raw.KeyP)
				for range 10 {
					s.step()
				}
				s.tap(0x26)
				s.tap(0x27)
				s.tap(0x28)
			} else {
				if m, err := reader.Replay(record); err != nil || m != meta {
					t.Fatal(m, err)
				}
				s.tap(3)
			}
			for n := 0; tm.Tick() < 60 && n < 170; n++ {
				s.step()
			}
			if tm.Tick() != 60 || host.ReplayError() != nil {
				t.Fatal(tm.Tick(), host.ReplayError())
			}
			hash := rewind.NewHasher()
			hash.U64(tm.Tick())
			for _, v := range []string{"presses", "moves", "lastCommand"} {
				hash.I64(s.field(v).Int())
			}
			hash.F32(s.field("Power").Float())
			hash.F32(s.get(0x20).Value)
			for _, id := range []uint64{0x15, 0x16, 0x26, 0x27} {
				hash.String(s.get(id).Item)
			}
			if live {
				record = reader.StopRecording()
				if !bytes.HasPrefix(record, []byte("aeinput 3\n")) || len(got) != 4 || s.field("moves").Int() != 1 || s.field("Power").Float() != 50 || s.get(0x16).Item != "Cell" || s.get(0x27).Item != "Fuse" || s.get(0x20).Value != 7 {
					t.Fatalf("invalid recording %v, %s", got, record)
				}
				expected, want = hash.Sum(), got
			} else if !slices.Equal(got, want) || hash.Sum() != expected {
				t.Fatalf("commands %v want %v, station state %x want %x", got, want, hash.Sum(), expected)
			}
			t.Logf("tick=%d fps=%d commands=%v state=%x", tm.Tick(), fps, got, hash.Sum())
			if !live {
				checkStationCrew(t, fps, lang)
				t.Logf("game %dfps/%s/ui-coop checked", fps, lang)
			}
		})
	}
}

func TestGameUIScreenSettingsTransaction(t *testing.T) {
	s := startStation(t)
	s.key(raw.KeyP)
	for range 10 {
		s.step()
	}
	before := s.get(0x30)
	if before.Invalid || before.Value != 1 {
		t.Fatalf("music setting not bound %v", before)
	}
	s.tap(0x30)
	if v := s.get(0x30).Value; v != .5 {
		t.Fatal(v)
	}
	s.key(raw.KeyEscape)
	for range 10 {
		s.step()
	}
	if v := s.get(0x30).Value; v != 1 {
		t.Fatal("draft persisted on escape", v)
	}
	s.key(raw.KeyP)
	for range 10 {
		s.step()
	}
	pauseTick := s.world.Time.Tick()
	s.tap(0x30)
	s.tap(0x31)
	if s.world.Time.Tick() != pauseTick {
		t.Fatal("apply advanced gameplay")
	}
	s.tap(0x28)
	for range 10 {
		s.step()
	}
	if v := s.get(0x30).Value; v != .5 {
		t.Fatal("applied value lost", v)
	}
}

func stationSnapshot(t *testing.T, s station) func() {
	t.Helper()
	tm := s.world.Time
	var timeKey clock.TimeState
	tm.Capture(&timeKey)
	type owner struct {
		k     rewind.Keyframer
		value rewind.Key
	}
	var owners []owner
	s.world.EachOwner(func(id string, v any) {
		k, ok := rewind.Of(v)
		if !ok {
			switch id {
			case "asset.loader", "render", "engine.problems", "engine.settings", "render2d.postfx", "save.store":
				return
			default:
				t.Fatal("unexpected missing keyframe for", id)
			}
		}
		owners = append(owners, owner{k, k.Capture(nil)})
	})
	return func() {
		tm.Restore(&timeKey)
		for _, o := range owners {
			o.k.Restore(o.value)
		}
		for _, o := range owners {
			if a, ok := o.k.(rewind.AfterRestorer); ok {
				a.AfterRestore()
			}
		}
	}
}

func TestGameUIScreenRewindPendingTransfer(t *testing.T) {
	s := startStation(t)
	s.key(raw.KeyP)
	for range 10 {
		s.step()
	}
	s.tap(0x26)
	s.tap(0x27)
	s.key(raw.KeyF10)
	tm := s.world.Time
	if tm.PauseCount() != 2 {
		t.Fatal("missing pause")
	}
	restore := stationSnapshot(t, s)
	for run := range 3 {
		if run > 0 {
			restore()
		}
		if tm.PauseCount() != 2 || s.field("moves").Int() != 0 || s.get(0x26).Item != "Fuse" || s.get(0x27).Item != "" {
			t.Fatalf("restore %d pause %d, transfer %d", run, tm.PauseCount(), s.field("moves").Int())
		}
		s.key(raw.KeyF10)
		s.tap(0x28)
		for range 14 {
			s.step()
		}
		if tm.Paused() || s.field("moves").Int() != 1 || s.get(0x27).Item != "Fuse" {
			t.Fatalf("run %d, pause %d moves %d", run, tm.PauseCount(), s.field("moves").Int())
		}
	}
}

func TestGameUIScreenIndependentLanguages(t *testing.T) {
	a, b := startStation(t), startStation(t)
	first, second := gameui.Of(a.world), gameui.Of(b.world)
	initial := i18n.Default().Language()
	defer i18n.Default().SetLanguage(initial)
	i18n.Default().SetLanguage("ru")
	a.step()
	b.step()
	if first.Language() != "en" || second.Language() != "en" {
		t.Fatalf("language changed with editor: %s %s", first.Language(), second.Language())
	}
	a.tap(6)
	a.tap(0x13)
	e := platform.Event{Kind: platform.EvTextInput}
	e.TextN = uint8(copy(e.Text[:], "Алла"))
	a.step(e)
	for _, lang := range []string{"ru", "ar", "en", "ru"} {
		if err := first.SetLanguage(lang); err != nil {
			t.Fatal(err)
		}
		a.step()
		b.step()
		if first.Language() != lang || second.Language() != "en" || b.get(3).Text != "Left" || i18n.Default().Language() != "ru" {
			t.Fatal("languages leaked")
		}
		if x := a.get(0x13); !x.Editing || !x.Focus[0] || x.Text != "Алла" {
			t.Fatalf("lost draft on %s: %+v", lang, x)
		}
	}
	if a.get(3).Text != "Влево" || a.get(0x10).Text != "Усилить" {
		t.Fatal("stale labels", a.get(3).Text, a.get(0x10).Text)
	}
	if text := first.Translate("station.items", locales.Args{"n": locales.Int(21)}).Text; text != "21 предмет" {
		t.Fatal(text)
	}
}

func TestGameUIScreenLocalizedMedia(t *testing.T) {
	s := startStation(t)
	host := gameui.Of(s.world)
	voices := audio.Of(s.world)
	base, _ := ids.ParseAssetID("14000000000000000000000000000050")
	variant, _ := ids.ParseAssetID("14000000000000000000000000000051")
	badge := s.get(0x40)
	first := voices.Play(base, audio.Options{}, s.root)
	if first == 0 {
		t.Fatal("no first voice")
	}
	s.tap(0x40)
	if host.Language() != "ru" || s.get(0x40).Style.Sprite == badge.Style.Sprite || s.get(0x40).Name != "Сменить язык" {
		t.Fatalf("button did not set language, got %s %q", host.Language(), s.get(0x40).Name)
	}
	clips := map[ids.AssetID]int{}
	voices.EachVoice(func(v audio.VoiceInfo) { clips[v.Clip]++ })
	if !voices.Playing(first) || clips[base] != 1 || clips[variant] != 1 {
		t.Fatalf("expected overlapping, distinct clips: %v", clips)
	}
	s.tap(0x40)
	if host.Language() != "ar" || s.get(0x40).Style.Sprite != badge.Style.Sprite {
		t.Fatal("expected base badge for Arabic")
	}
	if host.Translate("station.title", nil).Text != "محطة الإشارة" {
		t.Fatal("missing independent subtitle")
	}
}

func TestGameUIScreenPreferences(t *testing.T) {
	s := startStation(t)
	ui := gameui.Of(s.world)
	view := settings.Of(s.world)
	if view == nil {
		t.Fatal("missing settings.OpenView service")
	}
	s.key(raw.KeyF10)
	check := func() {
		if !view.Opened() || !ui.PreferencesOpen() || !view.InDocument() || s.world.Time.PauseCount() != 1 {
			t.Fatalf("menu %v document %v owner %v pause count %d", view.Opened(), ui.PreferencesOpen(), view.InDocument(), s.world.Time.PauseCount())
		}
	}
	check()
	view.Open()
	check()
	st, ok := engine.ServiceOf[*es.Store](s.world, es.ServiceID)
	if !ok {
		t.Fatal("settings store unavailable")
	}
	var saved []byte
	st.SetPersist(func(data []byte) error { saved = bytes.Clone(data); return nil })
	target := func(action string) gameui.ElementRef {
		t.Helper()
		for _, x := range ui.Elements(s.root) {
			if x.Action == "pref."+action {
				return ui.Find(ui.Root(s.root), x.Placement.String())
			}
		}
		t.Fatalf("missing field %s", action)
		return 0
	}
	press := func(action string) {
		t.Helper()
		if !ui.RequestFocus(target(action), 0) {
			t.Fatal("focus failed", action)
		}
		s.key(raw.KeyEnter)
	}
	press("search")
	var text platform.Event
	text.Kind = platform.EvTextInput
	text.SetText("accessibility.highContrast")
	s.step(text)
	s.key(raw.KeyEnter)
	check()
	press("toggle")
	if st.Bool(st.Key("accessibility.highContrast")) {
		t.Fatal("unapplied setting leaked")
	}
	press("apply")
	if !st.Bool(st.Key("accessibility.highContrast")) || !bytes.Contains(saved, []byte("highContrast")) {
		t.Fatalf("could not save edit %s", saved)
	}
	s.key(raw.KeyEscape)
	s.step()
	if view.Opened() || ui.PreferencesOpen() || s.world.Time.PauseCount() != 0 {
		t.Fatal("escape did not release system menu")
	}
	view.Open()
	check()
	view.Close()
	s.step()
	if ui.PreferencesOpen() || s.world.Time.PauseCount() != 0 {
		t.Fatal("CloseView did not release modal")
	}
}
