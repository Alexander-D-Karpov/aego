//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
	"go.akarpov.ru/aego/project"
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
	ui := ed.UI
	screen := mathx.Rect{W: ui.Size().X, H: ui.Size().Y}
	clickLabel := func(label string) {
		t.Helper()
		panel, visible := s.App.Workspace().Tree.PanelRect("asset.document/" + id.String())
		if !visible {
			t.Fatal("dialogue document not visible")
		}
		for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), label, 0, 0) {
			pt := item.Bounds.Center()
			if item.Text == label && item.Clip.Contains(pt) && panel.Contains(pt) {
				interopClick(t, s, pt.X, pt.Y)
				frame()
				return
			}
		}
		t.Fatalf("missing visible action %q", label)
	}
	initial := bytes.Clone(tab.Source.Code.Bytes())
	clickLabel(i18n.Tr("editor.dialogue.lines", "Lines"))
	shot("lines")
	rowClicked := false
	for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), "power", 0, 0) {
		pt := item.Bounds.Center()
		if item.Text == "power" && item.Clip.Contains(pt) && pt.Y > screen.H*.5 && pt.X < screen.W*.5 {
			interopClick(t, s, pt.X, pt.Y)
			frame()
			rowClicked = true
			break
		}
	}
	if !rowClicked {
		t.Fatal("missing power in the lines table")
	}
	shot("speaker")
	clickLabel(i18n.Tr("editor.dialogue.recordings", "Recordings"))
	frame()
	shot("recordings")
	clickLabel("power · en")
	frame()
	clickLabel(i18n.Tr("editor.dialogue.titles", "Subtitles"))
	clickLabel(i18n.Tr("editor.dialogue.add_cue", "+ Cue"))
	frame()
	if !tab.Dirty() {
		t.Fatal("cue did not dirty graph")
	}
	mixer := audio.ModuleOf(s.Engine)
	if mixer == nil {
		t.Fatal("audio module missing")
	}
	clickLabel(i18n.Tr("editor.dialogue.hear_cue", "Listen to cue"))
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		frame()
		if _, ok := mixer.PreviewPosition(); ok {
			break
		}
	}
	expectedClip, _ := s.Pipeline.Lookup("assets/voice/power.en.radio.wav")
	if frames, rate, ok := mixer.PreviewMemorySeekRange(); !ok || frames != 44100 || rate != 22050 || expectedClip.IsZero() || mixer.PreviewClip() != expectedClip {
		t.Fatal("selected cue did not reach the mixer", frames, rate, ok, mixer.PreviewClip())
	}
	// Other imports can publish while the cue is playing.
	s.App.Context().Loader.Drop(ids.NewAssetID())
	frame()
	if _, ok := mixer.PreviewPosition(); !ok || mixer.PreviewClip() != expectedClip {
		t.Fatal("unrelated asset change interrupted the selected cue")
	}
	clickLabel(i18n.Tr("editor.dialogue.stop_audio", "Stop audio"))
	if _, ok := mixer.PreviewPosition(); ok {
		t.Fatal("preview still playing")
	}
	clickLabel("+1")
	clickLabel(i18n.Tr("editor.dialogue.split", "Split"))
	frame()
	shot("split")
	halves, err := dialogue.Parse(tab.Source.Code.Bytes(), tab.Path)
	if err != nil || halves.Graph().Captions("power") == nil || len(halves.Graph().Captions("power").Cues()) != 2 {
		t.Fatal("split", err)
	}
	clickLabel(i18n.Tr("editor.dialogue.join", "Join"))
	frame()
	merged, err := dialogue.Parse(tab.Source.Code.Bytes(), tab.Path)
	if err != nil || merged.Graph().Captions("power") == nil || len(merged.Graph().Captions("power").Cues()) != 1 {
		t.Fatal("join", err)
	}
	clickLabel("Undo")
	if !bytes.Equal(tab.Source.Code.Bytes(), halves.Text()) {
		t.Fatal("undo join")
	}
	clickLabel("Undo")
	clickLabel("Undo")
	if !bytes.Equal(tab.Source.Code.Bytes(), initial) {
		t.Fatal("undo began on wrong document")
	}
	clickLabel(i18n.Tr("editor.dialogue.close_titles", "Back to graph"))
	frame()
	clickLabel("radio.operator")
	for range 2 {
		frame()
	}
	locID, ok := s.Pipeline.Lookup("assets/radio.aeloc")
	if !ok || ed.Docs.AssetDocument(locID) == nil {
		t.Fatal("speaker translation did not open")
	}
	shot("translation")
	if err = ed.Docs.CloseAsset(locID, false); err != nil {
		t.Fatal(err)
	}
	tab, err = ed.OpenAsset(id)
	if err != nil || tab.RevealElement == nil || !tab.RevealElement("incoming") {
		t.Fatal("missing dialogue link", err)
	}
	for range 2 {
		frame()
	}
	clickLabel(i18n.Tr("editor.dialogue.lines", "Lines"))
	if tab.Dirty() || !bytes.Equal(initial, tab.Source.Code.Bytes()) {
		t.Fatal("navigation changed dialogue")
	}
	clickLabel(i18n.Tr("editor.dialogue.lookup_port", "Find node at port · P"))
	for range 2 {
		frame()
	}
	if !sdl.TestTextInput("call") {
		t.Fatal("port picker input")
	}
	frame()
	shot("port")
	interopKey(t, s, input.KeyEnter, false)
	frame()
	calls, err := dialogue.Parse(tab.Source.Code.Bytes(), tab.Path)
	if err != nil || !bytes.Contains(tab.Source.Code.Bytes(), []byte("return ")) {
		t.Fatal("missing paired call", err)
	}
	sub, err := calls.Graph().Start("start", 1, 1, 0)
	if err != nil || sub.Node() != "power" || len(sub.Snapshot().Stack) != 0 {
		t.Fatal("call did not return", err)
	}
	clickLabel("Undo")
	if !bytes.Equal(initial, tab.Source.Code.Bytes()) {
		t.Fatal("undo did not remove call and entry together")
	}
	clickLabel(i18n.Tr("editor.dialogue.insert", "Insert"))
	changed := bytes.Clone(tab.Source.Code.Bytes())
	updated, err := dialogue.Parse(changed, tab.Path)
	if err != nil || !tab.Dirty() || bytes.Equal(initial, changed) {
		t.Fatal("insert did not update active document", err)
	}
	run, err := updated.Graph().Start("start", 1, 1, 0)
	if err != nil || run.Text() != "dialogue.new" {
		t.Fatal("insert did not preserve the edge", err)
	}
	shot("insert")
	clickLabel("Undo")
	if !bytes.Equal(initial, tab.Source.Code.Bytes()) {
		t.Fatal("insert not undone")
	}
	clickLabel("Redo")
	if !bytes.Equal(changed, tab.Source.Code.Bytes()) {
		t.Fatal("insert not redone")
	}
	clickLabel("Undo")
	clickLabel(i18n.Tr("editor.dialogue.test", "Test route"))
	clickLabel(i18n.Tr("editor.dialogue.start", "Start"))
	clickLabel(i18n.Tr("editor.dialogue.trace", "Step through nodes"))
	clickLabel(i18n.Tr("editor.dialogue.next_node", "Node →"))
	shot("trace")
	clickLabel(i18n.Tr("editor.dialogue.preview", "To preview"))
	clickLabel("listen")
	clickLabel("yes")
	shot("command")
	clickLabel("accepted")
	shot("complete")
	clickLabel(i18n.Tr("editor.dialogue.back", "Previous step"))
	clickLabel("failed")
	shot("failed")
	if tab.Dirty() || !bytes.Equal(initial, tab.Source.Code.Bytes()) {
		t.Fatal("preview modified the authoring document")
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	checkSequenceEditing(t, s, shot)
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
	face := func(frame string) {
		t.Helper()
		sc := pc.Scene()
		for _, item := range gameui.Of(pc.World()).Elements(sc.Find(sc.Root(), "Receiver")) {
			if item.Element.String() == "15100000000000000000000000000032" {
				if frame == "" && item.Style.Sprite.IsZero() || frame != "" && item.Style.Sprite.String() == "15d1000000000000000000000000000"+frame {
					return
				}
				t.Fatal("unexpected portrait", item.Style.Sprite, frame)
			}
		}
		t.Fatal("missing portrait slot")
	}
	wait("call", "Answer")
	face("")
	click("call")
	wait("reveal", "Show full line")
	face("2")
	shot("typing")
	wait("replay", "Replay  en")
	service := narrative.Of(pc.World())
	checkVoice := func(lang string) {
		t.Helper()
		id, ok := s.Pipeline.Lookup("assets/voice/power." + lang + ".radio.wav")
		if !ok || !service.Voiced(0) {
			t.Fatal("missing recording", lang)
		}
		var heard int
		audio.Of(pc.World()).EachVoice(func(v audio.VoiceInfo) {
			if v.Clip == id && mixer.BusName(int(v.Bus)) != "radio" {
				t.Fatalf("dialogue bypassed the radio output: %s", mixer.RouteLabel(int(v.Bus)))
			}
			if mixer.BusName(int(v.Bus)) == "radio" {
				if v.Clip != id {
					t.Fatalf("unexpected language, wanted %s, clip %s", lang, v.Clip.String())
				}
				heard++
			}
		})
		if heard != 1 {
			t.Fatal("active recordings", heard)
		}
	}
	checkVoice("en")
	click("language")
	wait("replay", "Ещё раз  en")
	checkVoice("en")
	click("replay")
	wait("replay", "Ещё раз  ru")
	checkVoice("ru")
	shot("voice")
	click("language")
	wait("replay", "Replay  ru")
	checkVoice("ru")
	click("reveal")
	wait("call", "Continue")
	click("call")
	wait("first", "I’ll do it")
	wait("second", "Not yet")
	if service.Voiced(0) {
		t.Fatal("recording survived change to choice")
	}
	observed, ok := service.Observe(id, 0)
	if !ok || observed.State.Node != "answer" || len(observed.Offers) != 2 || observed.Offers[0].ID != "yes" || observed.OwnerID.IsZero() {
		t.Fatal("missing observed choice", observed)
	}
	observed.Offers[0].ID = "changed"
	observed.State.Visited[0] = "changed"
	again, ok := service.Observe(id, 0)
	if !ok || again.Offers[0].ID != "yes" || again.State.Visited[0] == "changed" {
		t.Fatal("observation mutated game")
	}
	if _, ok := service.Observe(id, 1); ok {
		t.Fatal("wrong player")
	}
	if _, ok := service.Observe(locID, 0); ok {
		t.Fatal("wrong asset")
	}
	face("1")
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
	face("")
	old := pc.Scene()
	click("load")
	wait("first", "I’ll do it")
	if pc.Scene() == old {
		t.Fatal("load did not replace scene")
	}
	click("first")
	wait("", "I marked relays A and B on your panel.")
	shot("received")
	click("relayA")
	wait("", "Relays   1 / 2     •     Coins   7")
	click("talk")
	wait("", "Restore both relays before opening the airlock.")
	shot("locked")
	click("language")
	wait("option1", "")
	shot("locked-ru")
	click("language")
	wait("option2", "What happened?")
	click("option2")
	wait("reveal", "Show full line")
	click("reveal")
	wait("call", "Continue")
	click("call")
	wait("option2", "Back to work")
	click("option2")
	click("relayB")
	wait("", "Relays   2 / 2     •     Coins   7")
	click("talk")
	wait("", "Power restored. The east airlock is on your screen.")
	wait("skip", "Skip scene")
	shot("approach")
	click("skip")
	wait("option0", "Open airlock")
	wait("option1", "Keep sealed")
	face("1")
	shot("decision")
	click("option0")
	wait("skip", "Skip scene")
	shot("airlock")
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		if open, _ := savegame.Of(pc.World()).Global("gateOpen"); open.Bool {
			break
		}
		frame()
	}
	wait("", "Pressure equalized. The door is open.")
	shot("unlocked")
	click("skip")
	wait("radio", "Call back")
	wait("", "Relays   2 / 2     •     Coins   12")
	wait("", "Safe passage. Your crew earned five coins.")
	face("")
	shot("paid")
	for _, key := range []string{"mixer.bus", "mixer.send", "mixer.duck", "mixer.room", "mixer.snapshot", "mixer.voice", "cat.narrative", "file.sequence", "file.dialogue"} {
		if !ed.UI.Icons.Has(key) {
			t.Errorf("missing editor icon %q", key)
		}
	}
	s.App.Workspace().Switch(workspace.Audio)
	s.App.Workspace().Show(workspace.Mixer)
	frame()
	shot("mixer")
	panel, visible := s.App.Workspace().Tree.PanelRect(workspace.Mixer)
	if !visible {
		t.Fatal("mixer panel not visible")
	}
	for _, name := range []string{"Master", "Voice", "echo", "radio"} {
		found := false
		for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), name, 0, 0) {
			pt := item.Bounds.Center()
			if item.Text == name && panel.Contains(pt) && item.Clip.Contains(pt) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing visible mixer strip %s in %v", name, panel)
		}
	}
	pc.Stop()
	frame()
	if scene.Dirty() {
		t.Fatal("Play dirtied the level")
	}
}

func checkSequenceEditing(t *testing.T, s *Session, shot func(string)) {
	t.Helper()
	ed := s.App.Context()
	id, ok := s.Pipeline.Lookup("assets/airlock.aesequence")
	if !ok {
		t.Fatal("missing timeline")
	}
	tab, err := ed.OpenAsset(id)
	if err != nil || tab.Source == nil {
		t.Fatal(err)
	}
	for range 3 {
		interopStep(t, s)
	}
	shot("sequence")
	ui := ed.UI
	screen := mathx.Rect{W: ui.Size().X, H: ui.Size().Y}
	find := func(text string) mathx.Vec2 {
		t.Helper()
		panel, ok := s.App.Workspace().Tree.PanelRect("asset.document/" + id.String())
		if ok {
			for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), text, 0, 0) {
				p := item.Bounds.Center()
				if item.Text == text && item.Clip.Contains(p) && panel.Contains(p) {
					return p
				}
			}
		}
		t.Fatalf("missing timeline control %q", text)
		return mathx.Vec2{}
	}
	click := func(label string) {
		t.Helper()
		p := find(label)
		interopClick(t, s, p.X, p.Y)
		interopStep(t, s)
	}
	pointer := func(p mathx.Vec2, kind int) {
		t.Helper()
		if !sdl.TestPointerEvent(p.X, p.Y, kind) {
			t.Fatal("timeline pointer")
		}
		interopStep(t, s)
	}
	drag := func(cancel bool) {
		t.Helper()
		p := find("Press")
		pointer(p, 0)
		pointer(p, 1)
		for range 4 {
			p.X += 9
			pointer(p, 0)
			if tab.Dirty() {
				t.Fatal("drag wrote multiple snapshots")
			}
		}
		if cancel {
			interopKey(t, s, input.KeyEscape, false)
		}
		pointer(p, 2)
		interopStep(t, s)
	}
	before := bytes.Clone(tab.Source.Code.Bytes())
	drag(true)
	if tab.CanUndo() || tab.Dirty() || !bytes.Equal(tab.Source.Code.Bytes(), before) {
		t.Fatal("escape committed drag")
	}
	drag(false)
	moved := bytes.Clone(tab.Source.Code.Bytes())
	if !tab.Dirty() || !tab.CanUndo() {
		t.Fatal("timeline drag did not change clip")
	}
	after, err := sequence.Parse(moved, tab.Path)
	if err != nil {
		t.Fatal(err)
	}
	original, err := sequence.Parse(before, tab.Path)
	if err != nil {
		t.Fatal(err)
	}
	if original.Program().Revision() == after.Program().Revision() {
		t.Fatal("timeline changed only presentation")
	}
	shot("sequence-drag")
	if err := tab.Binding.Undo(); err != nil || tab.Dirty() || tab.CanUndo() || !bytes.Equal(tab.Source.Code.Bytes(), before) {
		t.Fatal("one gesture must undo in one step", err)
	}
	interopStep(t, s)
	if err := tab.Binding.Redo(); err != nil || !bytes.Equal(tab.Source.Code.Bytes(), moved) {
		t.Fatal("redo changed movement", err)
	}
	interopStep(t, s)
	if err := tab.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	interopStep(t, s)
	click("Press")
	// Follow the first two transport rows and check the editor clock after every seek.
	seek := func(column, row int, expected string) {
		t.Helper()
		first := find(i18n.Tr("editor.sequence.play", "Play"))
		second := find(i18n.Tr("editor.sequence.stop", "Stop"))
		interopClick(t, s, first.X+float32(column-2)*(second.X-first.X), first.Y+float32(row)*(ui.Theme.RowHeight+4))
		interopStep(t, s)
		find(expected)
	}
	seek(0, 0, "00:00:00.000")
	seek(4, 0, "00:00:00.017")
	seek(1, 0, "00:00:00.000")
	seek(1, 1, "00:00:00.500")
	seek(3, 1, "00:00:02.000")
	seek(2, 1, "00:00:00.000")
	seek(5, 0, "00:00:08.000")
	seek(0, 1, "00:00:02.000")
	click(i18n.Tr("editor.sequence.play", "Play"))
	for range 3 {
		interopStep(t, s)
	}
	click(i18n.Tr("editor.sequence.stop", "Stop"))
	if tab.Dirty() || tab.CanUndo() {
		t.Fatal("scrub changed the document")
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
}
