package gameui

import (
	"fmt"
	"strings"
	"testing"

	access "go.akarpov.ru/aego/contracts/accessibility"
	nav "go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
)

type speechLog struct {
	spoken  []access.Announcement
	stopped int
}

func (l *speechLog) Speak(a access.Announcement) { l.spoken = append(l.spoken, a) }
func (l *speechLog) Stop()                       { l.stopped++ }

func bilingual(t *testing.T, h *Host) {
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err := table.Add("station", "go", "", "Launch"); err != nil {
		t.Fatal(err)
	}
	if err := table.Set(0, "ru", "other", "Старт", locales.Ready); err != nil {
		t.Fatal(err)
	}
	p, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.useCatalog(i18n.NewGameCatalog(p), "en", locales.Pseudo{}); err != nil {
		t.Fatal(err)
	}
}
func TestSemanticScopeAndSpeech(t *testing.T) {
	source := controlSource(
		"button rect=[0,0,90,44] menu=true accessibleKey=\"station.go\" target=node(\"00000000000000000000000000000002\")",
		"dialog rect=[8,10,320,180] children=[node(\"00000000000000000000000000000003\")]",
		"textInput rect=[10,8,240,44] text=\"private\" accessibleName=\"Alias\"",
		"button rect=[0,144,120,46] text=\"invisible\" hidden=true")
	h, k, s := controls(t, strings.Replace(source, `,node("00000000000000000000000000000003"),`, ",", 1))
	h.world = engine.NewWorld("local")
	bilingual(t, h)
	log := &speechLog{}
	h.world.SetView(access.SpeechService, access.Speech(log))
	h.setupAccess()
	h.inputs[0].focus = s.at(k, 1)
	for range 60 {
		h.present(.01, 0)
	}
	if len(log.spoken) != 1 || log.spoken[0].Text != "Launch" {
		t.Fatal(log)
	}
	if err := h.SetLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	h.present(.01, 0)
	if log.stopped == 0 || len(log.spoken) != 2 || log.spoken[1].Text != "Старт" {
		t.Fatal(log)
	}
	h.sendTest(nav.Menu)
	h.present(.01, 0)
	nodes := h.Semantics(0)
	if len(nodes) != 2 || nodes[0].Role != "dialog" || nodes[1].Name != "Alias" || !nodes[1].Focused || nodes[1].Value != "" || nodes[1].Parent != nodes[0].ID {
		t.Fatal(nodes)
	}
	h.editInput(s.at(k, 3), 0, false)
	h.insertText(s.at(k, 3), "secret")
	h.editInput(s.at(k, 3), 0, true)
	h.present(.1, 0)
	if strings.Contains(fmt.Sprint(log, nodes), "private") || strings.Contains(fmt.Sprint(log, nodes), "secret") || log.spoken[len(log.spoken)-1].Reason != "confirm" {
		t.Fatal(log, nodes)
	}
	h.SetSpeech(nil)
	h.dismiss(0)
	h.present(.02, 0)
}
func TestCaptionTimeline(t *testing.T) {
	h, _, _ := controls(t, controlSource("button rect=[0,0,90,44]"))
	bilingual(t, h)
	h.EnableCaptions(false, true)
	style := defaultCaptionStyle()
	style.Size = 29
	sound := Caption{ID: "door", Key: "station.go", Player: 1, Start: .2, Sound: true, Duration: 1, Style: &style}
	if err := h.ShowCaption(sound); err != nil {
		t.Fatal(err)
	}
	style.Size = 40
	if err := h.ShowCaption(Caption{ID: "speech", Speaker: "Ada", Key: "station.go", Player: 1, Priority: 9}); err != nil {
		t.Fatal(err)
	}
	h.advanceCaptions(1, 0)
	if _, ok := h.ActiveCaption(1); ok {
		t.Fatal("paused game caption advanced")
	}
	h.advanceCaptions(.25, .25)
	if v, ok := h.ActiveCaption(1); !ok || v.Text != "Launch" || v.Style.Size != 29 {
		t.Fatal(v)
	}
	if _, ok := h.ActiveCaption(0); ok {
		t.Fatal("wrong viewport")
	}
	if err := h.SetLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.ActiveCaption(1); v.Text != "Старт" {
		t.Fatal(v)
	}
	h.EnableCaptions(true, true)
	if v, _ := h.ActiveCaption(1); v.Text != "Ada — Старт" {
		t.Fatal(v)
	}
	h.ClearCaption("speech")
	snap := h.Capture(nil)
	h.advanceCaptions(3, 3)
	if _, ok := h.ActiveCaption(1); ok {
		t.Fatal("expired")
	}
	h.Restore(snap)
	h.AfterRestore()
	if v, _ := h.ActiveCaption(1); v.Text != "Старт" {
		t.Fatal(v)
	}
	h.SetOutput(1, mathx.Rect{X: .5, W: .5, H: 1})
	h.ReserveCaptionHUD(1, .25)
	h.surface.SafeInsets = [4]float32{0, 10, 20, 5}
	if r := h.captionArea(1, 400, 240); r.X != 200 || r.W != 180 || r.Y != 10 || r.H != 170 {
		t.Fatal(r)
	}
	h.list.Reset()
	h.paintCaptions(400, 240)
	if h.list.Empty() {
		t.Fatal("empty overlay")
	}
	for i := maxCaptions; i >= 0; i-- {
		_ = h.ShowCaption(Caption{ID: fmt.Sprintf("test.%02d", i), Key: "station.go", Sound: true, Priority: 3, Player: 1, Duration: 1, Unscaled: true})
	}
	if dropped, reason := h.CaptionDrops(); dropped != 2 || reason == "" {
		t.Fatal(dropped, reason)
	}
	if v, _ := h.ActiveCaption(1); v.ID != "test.00" {
		t.Fatal(v)
	}
	h.advanceCaptions(1.1, 0)
	if _, ok := h.ActiveCaption(1); ok {
		t.Fatal("real clock stopped")
	}
}
func TestProfileContrastAndScale(t *testing.T) {
	h, _, s := controls(t, controlSource("button rect=[0,0,90,44] text=\"Go\""))
	h.settings = settings.New()
	h.accessKeys = access.Preferences{TextScale: "test.size", Flash: "test.flash", Motion: "test.motion", HighContrast: "test.contrast"}
	h.scaleKey = "test.scale"
	for i, id := range []string{"test.size", "test.scale", "test.flash", "test.motion", "test.contrast"} {
		d := settings.Desc{ID: id, Owner: "test", Flags: settings.User, Kind: schema.KindBool}
		if i < 2 {
			d.Kind = schema.KindFloat64
			d.Default = schema.Float64(1)
		}
		if _, err := h.settings.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	h.settings.Start()
	h.BeginInput(h.surface)
	initial := s.scale
	if err := h.settings.Override(1, schema.Float64(2)); err != nil {
		t.Fatal(err)
	}
	h.BeginInput(h.surface)
	if s.scale != initial || s.viewport.TextScale != 2 {
		t.Fatal("text changed geometry")
	}
	if err := h.settings.Override(2, schema.Float64(1.5)); err != nil {
		t.Fatal(err)
	}
	for i := settings.Key(3); i <= 5; i++ {
		if err := h.settings.Override(i, schema.Bool(true)); err != nil {
			t.Fatal(err)
		}
		h.BeginInput(h.surface)
		if h.noFlash != true || h.reduced != (i >= 4) || h.contrast != (i == 5) {
			t.Fatal(i)
		}
	}
	if s.scale != 1.5*initial || s.viewport.TextScale != 2 {
		t.Fatal("UI scale")
	}
	lum := func(c mathx.Color) float32 {
		return .2126*mathx.SRGBToLinear(c.R) + .7152*mathx.SRGBToLinear(c.G) + .0722*mathx.SRGBToLinear(c.B)
	}
	contrast := func(a, b mathx.Color) float32 { x, y := lum(a), lum(b); return (max(x, y) + .05) / (min(x, y) + .05) }
	for _, bits := range []uidoc.State{0, uidoc.Pressed, uidoc.Selected, uidoc.Hover} {
		st := s.template.Items[1].Style(bits|uidoc.Contrast|uidoc.Focus, nil)
		t.Logf("state=%d text=%.2f focus=%.2f", bits, contrast(st.Ink, st.Fill), contrast(st.Focus, st.Fill))
		if contrast(st.Ink, st.Fill) < 4.5 || contrast(st.Focus, st.Fill) < 3 {
			t.Fatal(st)
		}
	}
}

func TestReducedFlashingAcrossFrames(t *testing.T) {
	h, _, s := controls(t, controlSource("button rect=[0,0,90,44] text=\"Go\""))
	for _, reduce := range []bool{false, true} {
		h.noFlash = reduce
		changes := 0
		previous := h.paintStyle(s, 1, 0).Fill
		for frame := range 120 {
			var flags uidoc.State
			if frame%10 < 5 {
				flags = uidoc.Pressed
			}
			h.present(1.0/60, 1.0/60)
			next := h.paintStyle(s, 1, flags).Fill
			if previous != next {
				changes++
			}
			previous = next
		}
		t.Log("reduce", reduce, "transitions", changes)
		if !reduce && changes < 20 || reduce && changes != 0 {
			t.Fatal("flashing sequence")
		}
	}
}

type recordedSeat int

func (s recordedSeat) Voiced(p int) bool { return int(s) == p }

func TestDialogueSpeechPriorityAndLabels(t *testing.T) {
	h, k, s := controls(t, controlSource(
		`button rect=[0,0,180,40] bindings=[{source=param path="reply" target=text optional=true fallback="Choose"}]`,
		`button rect=[0,50,180,40] text="OK" accessibleName="Accept mission"`,
		`textInput rect=[0,100,180,40] text="private"`,
	))
	h.world = engine.NewWorld("crew")
	log := new(speechLog)
	h.SetSpeech(log)
	if err := h.SetText(s.reference(0), "reply", "Try again"); err != nil {
		t.Fatal(err)
	}
	h.present(.01, 0)
	for i, want := range []string{"Try again", "Accept mission", "textInput"} {
		info := h.Elements(s.node)[i+1]
		node, ok := h.semantic(k, s, i+1, 0)
		if !ok || info.Name != want || node.Name != want || strings.Contains(node.Value, "private") {
			t.Fatal(info.Name, node, want)
		}
	}
	h.world.SetView(access.DialogueCaptions, recordedSeat(1))
	before := len(log.spoken)
	h.announceControl(s.at(k, 1), 0, "focus")
	if h.ReadLine(0, "en", "Stand by") || len(log.spoken) != before {
		t.Fatal("screen reader spoke over another player's recording")
	}
	h.world.RemoveService(access.DialogueCaptions)
	if !h.ReadLine(0, "en", "Stand by") {
		t.Fatal("reader was not resumed")
	}
	h.announce("Notice", 1, "notice")
	h.EndLine(1)
	if h.last.Text != "Stand by" || len(log.spoken) != before+1 {
		t.Fatal(log)
	}
	h.EndLine(0)
	h.announceControl(s.at(k, 2), 0, "focus")
	if h.last.Text != "Accept mission" {
		t.Fatal(log)
	}
}
