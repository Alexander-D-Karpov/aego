//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/capture"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

func TestGameRecordingNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s, dir := openRecordingProject(t)
	const level = "scenes/main.aescene"
	var err error
	defer s.Close()

	step := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal(s.Engine.Err())
		}
	}
	for range 5 {
		step()
	}
	ed := s.App.Context()
	pc := s.App.Play()
	if err = pc.Start(ed.Docs.Find(level)); err != nil {
		t.Fatal(err)
	}
	ws := s.App.Workspace()
	ws.Show(workspace.Game)
	ws.Focus(workspace.Game)
	for range 8 {
		step()
	}
	panel, ok := ws.Tree.PanelRect(workspace.Game)
	if !ok {
		t.Fatal("game panel hidden")
	}
	h := ed.UI.Theme.BarHeight
	dx, dy := panel.X+6, panel.Y+h+10
	if panel.W > 520 {
		dx, dy = panel.X+panel.W-h-12, panel.Y+6
	}
	click := func(x, y float32) {
		t.Helper()
		interopClick(t, s, x, y)
		step()
		if pc.Captured() {
			t.Fatalf("recording button sent input to the game at %.1f %.1f in %v", x, y, panel)
		}
	}
	button := func(i int) { t.Helper(); click(panel.X+12+(float32(i)+.5)*(h-4), panel.Y+h*1.5+10) }
	click(dx+6+(h-6)/2, dy+h/2)
	out := os.Getenv("AEGO_SCREEN_SHOTS")
	if out != "" {
		if err = os.MkdirAll(out, 0755); err != nil {
			t.Fatal(err)
		}
		var panelPic *image.RGBA
		s.Engine.CaptureFrame(func(img *image.RGBA, e error) { panelPic, err = img, e })
		step()
		if err != nil || panelPic == nil {
			t.Fatal(err)
		}
		f, e := os.Create(filepath.Join(out, "recording-panel.png"))
		if e != nil {
			t.Fatal(e)
		}
		if e = png.Encode(f, panelPic); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
	toggle := func(label string) {
		t.Helper()
		for _, v := range s.App.UIList().TestDrawnItems(mathx.Rect{W: 1440, H: 860}, ed.UI.Font(), label, 0, 0) {
			pt := v.Bounds.Center()
			if v.Text == label && panel.Contains(pt) && v.Clip.Contains(pt) {
				click(pt.X, pt.Y)
				return
			}
		}
		t.Fatal("missing control", label)
	}
	files := func(ext string) []string {
		paths, err := filepath.Glob(filepath.Join(dir, capture.Dir, "*."+ext))
		if err != nil {
			t.Fatal(err)
		}
		return paths
	}
	latest := func(ext string, count int) []byte {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for len(files(ext)) < count && time.Now().Before(deadline) {
			step()
		}
		if got := len(files(ext)); got != count {
			t.Fatal(ext, got, count)
		}
		step()
		data, err := os.ReadFile(files(ext)[count-1])
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	shot := func(name string, n int) []byte {
		t.Helper()
		button(1)
		data := latest("png", n)
		img, e := png.Decode(bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		if img.Bounds().Dx() != int(panel.W) || img.Bounds().Dy() != int(panel.H) {
			t.Fatal(img.Bounds(), panel)
		}
		if out != "" {
			if e = os.WriteFile(filepath.Join(out, name+".png"), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
		return data
	}
	whole := shot("game-hud", 1)
	toggle("+ HUD")
	world := shot("game-world", 2)
	if bytes.Equal(whole, world) {
		t.Fatal("HUD remained visible when excluded")
	}
	host := gameui.Of(pc.World())
	host.EnableCaptions(true, true)
	if err = host.ShowCaption(gameui.Caption{ID: "monitor", Key: "radio.storm", Player: -1}); err != nil {
		t.Fatal(err)
	}
	step()
	text := shot("game-titles", 3)
	if bytes.Equal(text, world) || bytes.Equal(text, whole) {
		t.Fatal("caption-only pass")
	}
	toggle("+ " + i18n.Tr("editor.record.captions", "Captions"))
	if !bytes.Equal(world, shot("game-bare", 4)) {
		t.Fatal("caption leaked into the world pass")
	}
	// Compare both camera selections against their exact area in the combined PNG.
	sc := pc.Scene()
	main, ok := scene.Get[render2d.Camera2D](sc, sc.Find(sc.Root(), "Camera"))
	if !ok {
		t.Fatal("missing main camera")
	}
	other, ok := scene.Get[render2d.Camera2D](sc, sc.Find(sc.Root(), "Airlock"))
	if !ok {
		t.Fatal("missing second camera")
	}
	before, after := *main, *other
	main.Viewport = mathx.Rect{W: 1, H: .4}
	other.Viewport = mathx.Rect{Y: .4, W: 1, H: .6}
	other.Active = true
	other.Order = main.Order + 1
	for range 3 {
		step()
	}
	all, err := png.Decode(bytes.NewReader(shot("game-split", 5)))
	if err != nil {
		t.Fatal(err)
	}
	views := pc.Views()
	if len(views) != 2 {
		t.Fatalf("expected two outputs: %+v", views)
	}
	choice := i18n.Tr("editor.record.whole", "All views")
	var covered int
	for i, v := range views {
		rect := v.Viewport
		bounds := image.Rect(int(rect.X+.5), int(rect.Y+.5), int(rect.X+rect.W+.5), int(rect.Y+rect.H+.5))
		if !bounds.In(all.Bounds()) || bounds.Empty() || bounds == all.Bounds() {
			t.Fatal(bounds, all.Bounds())
		}
		covered += bounds.Dx() * bounds.Dy()
		toggle(choice)
		choice = i18n.Note("editor.record.view", "View {n}", i18n.Str("n", []string{"1", "2"}[i]))
		button(1)
		single, err := png.Decode(bytes.NewReader(latest("png", 6+i)))
		if err != nil || single.Bounds().Size() != bounds.Size() {
			t.Fatal("crop dimensions", i, bounds, err)
		}
		for y := range bounds.Dy() {
			for x := range bounds.Dx() {
				if single.At(x, y) != all.At(bounds.Min.X+x, bounds.Min.Y+y) {
					t.Fatalf("camera %d mismatched pixel %d,%d in %v: %v != %v", i, x, y, bounds, single.At(x, y), all.At(bounds.Min.X+x, bounds.Min.Y+y))
				}
			}
		}
	}
	if covered != all.Bounds().Dx()*all.Bounds().Dy() {
		t.Fatal("output seam", covered, all.Bounds())
	}
	toggle(choice)
	*main, *other = before, after
	// The radio panel is the only content on the opening camera.
	toggle("− HUD")
	for range 3 {
		step()
	}
	button(2)
	pc.SetCapture(true, mathx.V2(panel.X, panel.Y), mathx.V2(panel.W, panel.H))
	for range 8 {
		step()
	}
	indicator := false
	for _, v := range s.App.UIList().TestDrawnItems(mathx.Rect{W: 1440, H: 860}, ed.UI.Font(), "REC ", 0, 0) {
		pt := v.Bounds.Center()
		if v.Clip.Contains(pt) && panel.Contains(pt) {
			indicator = true
		}
	}
	if !indicator || !pc.Captured() {
		t.Fatal("recording indicator missing while playing")
	}
	pc.SetCapture(false, mathx.Vec2{}, mathx.Vec2{})
	step()
	clock := func(label string) float64 {
		t.Helper()
		for _, item := range s.App.UIList().TestDrawnItems(mathx.Rect{W: 1440, H: 860}, ed.UI.Font(), label+" ", 0, 0) {
			var seconds float64
			pt := item.Bounds.Center()
			if panel.Contains(pt) && item.Clip.Contains(pt) {
				if _, e := fmt.Sscanf(item.Text, label+" %f s", &seconds); e == nil {
					return seconds
				}
			}
		}
		t.Fatal("missing game recording clock", label)
		return 0
	}
	button(1)
	step()
	held := i18n.Tr("editor.record.paused", "Paused")
	stopped, tick := clock(held), pc.Ticks()
	for start := time.Now(); time.Since(start) < 300*time.Millisecond; {
		step()
	}
	if clock(held) != stopped || pc.Ticks() <= tick {
		t.Fatal("recorder pause affected game clock", stopped, clock(held), tick, pc.Ticks())
	}
	button(1)
	step()
	pc.Pause()
	step()
	frozen, started := pc.Ticks(), clock("REC")
	original := panel
	for i := range 2 {
		if ws.ToggleMaximize(workspace.Game) != (i == 0) {
			t.Fatal("resize during capture")
		}
		for range 4 {
			step()
		}
		panel, ok = ws.Tree.PanelRect(workspace.Game)
		if !ok || pc.Ticks() != frozen {
			t.Fatal("world ran while paused", ok, frozen, pc.Ticks())
		}
		t.Logf("paused world at tick %d, Game View %v", frozen, panel)
		if original == panel && ws.Tree.Maximized() == workspace.Game {
			t.Fatal("unchanged Game View during maximize")
		}
	}
	for start := time.Now(); time.Since(start) < 300*time.Millisecond; {
		step()
	}
	resumed := clock("REC")
	if resumed-started < .2 || pc.Ticks() != frozen || panel != original {
		t.Fatal("capture clock stopped with world, or layout not restored", started, resumed, frozen, pc.Ticks(), panel, original)
	}
	pc.Pause()
	for range 8 {
		step()
	}
	if pc.Ticks() <= frozen {
		t.Fatal("simulation did not resume")
	}
	button(2)
	data := latest("mkv", 1)
	movie, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if movie.Frames() < 2 || movie.Samples() < 1 || movie.Format().Channels != 2 {
		t.Fatal(movie.Frames(), movie.Samples(), movie.Format())
	}
	rate := int64(movie.Format().Rate)
	if movie.Duration() < int64((resumed-.1)*float64(matroska.Second)) || movie.Samples() != movie.Duration()*rate/matroska.Second && movie.Samples() != movie.Duration()*rate/matroska.Second+1 {
		t.Fatal("audio and video duration disagree", movie.Duration(), movie.Samples(), resumed)
	}
	for index := range movie.Frames() {
		img, e := movie.Decode(index)
		if e != nil || img.Bounds() != all.Bounds() {
			t.Fatal("inconsistent image dimensions", index, e)
		}
		lit := 0
		for y := 0; y < img.Bounds().Dy(); y += 8 {
			for x := 0; x < img.Bounds().Dx(); x += 8 {
				r, g, b, _ := img.At(x, y).RGBA()
				if max(r, g, b) > 170*257 {
					lit++
				}
			}
		}
		if lit < 12 {
			t.Fatal("empty frame during pause or resize", index, lit)
		}
	}
	if out != "" {
		if err = os.WriteFile(filepath.Join(out, "game.mkv"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%+v, %d frames, %d PCM pairs", movie.Format(), movie.Frames(), movie.Samples())
}

func openRecordingProject(t *testing.T) (*Session, string) {
	t.Helper()
	return recordingWithCut(t, "")
}

func recordingWithCut(t *testing.T, cut string) (*Session, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"assets", "scripts", "scenes"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join("../../examples/last-signal", name))); err != nil {
			t.Fatal(err)
		}
	}
	if cut != "" {
		if err := os.WriteFile(filepath.Join(dir, "assets/airlock.aesequence"), []byte(cut), 0644); err != nil {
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

	return s, dir
}

func TestSequencePreviewNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s, _ := recordingWithCut(t, `sequence version=1 {
 duration=211680000 fps=60
 role id="Airlock" {kind="actor"}
 role id="Receiver" {kind="screen"}
 track id="Move" {kind="pose" role="Airlock" property="x"
   clip id="Travel" {start=0 end=211680000 key {at=0 value=3} key {at=70560000 value=9}}}
 track id="Voice" {kind="voice" role="Receiver" property="line"
   clip id="Storm" {start=0 end=211680000 asset=asset("15a10000000000000000000000000005")}}
 marker id="loot" {at=0 kind="add" target="coins" value=100 group="bonus" scope="world"}
}`)
	defer s.Close()
	step := func() { t.Helper(); interopStep(t, s) }
	for range 5 {
		step()
	}
	ed := s.App.Context()
	doc := ed.Doc()
	original := doc.Scene()
	actor := original.Find(original.Root(), "Airlock")
	original.SetPosition(actor, mathx.V2(14, 7))
	doc.MarkDirty()
	before := bytes.Clone(doc.PreviewBytes())
	history := doc.History.Cursor()
	profile := s.Settings.EncodeProfile()
	id, ok := s.Pipeline.Lookup("assets/airlock.aesequence")
	if !ok {
		t.Fatal("missing cut")
	}
	tab, err := ed.OpenAsset(id)
	if err != nil || tab.Source == nil {
		t.Fatal(err)
	}
	for range 4 {
		step()
	}
	ui := ed.UI
	screen := mathx.Rect{W: ui.Size().X, H: ui.Size().Y}
	center := func(label string) mathx.Vec2 {
		t.Helper()
		for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), label, 0, 0) {
			p := item.Bounds.Center()
			if item.Text == label && item.Clip.Contains(p) {
				return p
			}
		}
		t.Fatalf("missing %q", label)
		return mathx.Vec2{}
	}
	click := func(p mathx.Vec2) { t.Helper(); interopClick(t, s, p.X, p.Y); step() }
	check := func(x float32) {
		t.Helper()
		preview := ed.SequencePreview()
		if preview == nil || preview == original {
			t.Fatal("no isolated view")
		}
		if got := preview.Local(preview.Handle(original.ID(actor))).Position; got != mathx.V2(x, 7) {
			t.Fatalf("preview %v, expected x=%v", got, x)
		}
		if !bytes.Equal(before, doc.PreviewBytes()) || !doc.Dirty() || tab.Dirty() {
			t.Fatal("scrub changed source")
		}
	}
	click(center(i18n.Tr("editor.sequence.preview", "Preview")))
	check(3)
	stop := center(i18n.Tr("editor.sequence.stop", "Stop"))
	// The frame controls flank Play and Stop in the ten-column transport row.
	rng := center(i18n.Tr("editor.sequence.range", "Range"))
	width := (rng.X - stop.X) / 3
	click(mathx.V2(stop.X+width, stop.Y))
	check(3.1)
	click(mathx.V2(stop.X-2*width, stop.Y))
	check(3)
	// Solo is the last button under the voice track title.
	voice := center("Storm")
	var solo mathx.Vec2
	for _, item := range s.App.UIList().TestDrawnItems(screen, ui.Font(), "Voice  ·", 0, 0) {
		solo = mathx.V2(item.Bounds.X-21+float32(226)*.9, item.Bounds.Center().Y+ui.Theme.RowHeight+3)
	}
	if solo.X == 0 {
		t.Fatal("voice track title")
	}
	click(solo)
	check(14)
	click(solo)
	check(3)
	click(voice)
	mixer := audio.ModuleOf(s.Engine)
	if mixer == nil {
		t.Fatal("missing mixer")
	}
	click(center(i18n.Tr("editor.sequence.listen", "Listen")))
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		step()
		if _, ok := mixer.PreviewPosition(); ok {
			break
		}
	}
	incident, _ := s.Pipeline.Lookup("assets/voice/incident.en.radio.wav")
	if _, ok := mixer.PreviewPosition(); !ok || incident.IsZero() || mixer.PreviewClip() != incident {
		t.Fatal("missing take", mixer.PreviewClip())
	}
	click(stop)
	if _, ok := mixer.PreviewPosition(); ok || ed.SequencePreview() != nil {
		t.Fatal("Stop left preview output")
	}
	if !doc.Dirty() || tab.Dirty() || history != doc.History.Cursor() || !bytes.Equal(before, doc.PreviewBytes()) || !bytes.Equal(profile, s.Settings.EncodeProfile()) {
		t.Fatal("preview modified source, history or player settings")
	}
}

func TestSequenceRecordingNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s, dir := openRecordingProject(t)
	defer s.Close()
	step := func() { t.Helper(); interopStep(t, s) }
	for range 4 {
		step()
	}
	ed := s.App.Context()
	before := bytes.Clone(ed.Doc().PreviewBytes())
	id, ok := s.Pipeline.Lookup("assets/airlock.aesequence")
	if !ok {
		t.Fatal("missing timeline")
	}
	tab, err := ed.OpenAsset(id)
	if err != nil || tab.Source == nil {
		t.Fatal(err)
	}
	for range 4 {
		step()
	}
	screen := mathx.Rect{W: ed.UI.Size().X, H: ed.UI.Size().Y}
	out := os.Getenv("AEGO_SCREEN_SHOTS")
	shot := func(name string) {
		t.Helper()
		if out == "" {
			return
		}
		if err = os.MkdirAll(out, 0755); err != nil {
			t.Fatal(err)
		}
		var picture *image.RGBA
		s.Engine.CaptureFrame(func(img *image.RGBA, e error) { picture, err = img, e })
		step()
		if err != nil || picture == nil {
			t.Fatal(err)
		}
		f, e := os.Create(filepath.Join(out, name+".png"))
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		if e = png.Encode(f, picture); e != nil {
			t.Fatal(e)
		}
	}
	click := func(label string) {
		t.Helper()
		for _, item := range s.App.UIList().TestDrawnItems(screen, ed.UI.Font(), label, 0, 0) {
			p := item.Bounds.Center()
			if item.Text == label && item.Clip.Contains(p) {
				interopClick(t, s, p.X, p.Y)
				step()
				return
			}
		}
		shot("missing")
		t.Fatalf("missing %q", label)
	}
	key := func(k input.Scancode) { t.Helper(); interopKey(t, s, k, false) }
	edit := func(value string) {
		t.Helper()
		interopKey(t, s, input.KeyA, true)
		if !sdl.TestTextInput(value) {
			t.Fatal("no text input")
		}
		step()
	}
	click(i18n.Tr("editor.record.export", "Export range"))
	shot("range")
	if !ed.UI.ModalActive() {
		t.Fatal("range form did not open")
	}
	edit("480x270")
	key(input.KeyTab)
	edit("4")
	for range 7 {
		key(input.KeyTab)
	}
	pathsByRole := []string{"/Airlock/Handle", "/Airlock/Operator", "/Airlock", "/Receiver", "/Airlock/Handle"}
	for _, path := range pathsByRole {
		edit(path)
		key(input.KeyTab)
	}
	key(input.KeyEnter)
	step()
	if ed.SequenceCapture != nil || ed.UI.ModalActive() {
		t.Fatal("accepted missing choice")
	}
	if _, err := os.Stat(filepath.Join(dir, capture.Dir)); !os.IsNotExist(err) {
		t.Fatal("missing choice created output", err)
	}
	click(i18n.Tr("editor.record.export", "Export range"))
	for range 8 + len(pathsByRole) {
		key(input.KeyTab)
	}
	key(input.KeyDown)
	key(input.KeyTab)
	key(input.KeyDown)
	shot("route")
	key(input.KeyTab)
	key(input.KeyTab)
	key(input.KeyTab)
	edit("7")
	key(input.KeyTab)
	edit("0")
	for range 3 {
		key(input.KeyTab)
	}
	edit("!/Airlock/Door")
	shot("facts")
	key(input.KeyEnter)
	if ed.SequenceCapture == nil {
		shot("start-failed")
		t.Fatal("export did not start")
	}
	deadline := time.Now().Add(45 * time.Second)
	for ed.SequenceCapture != nil {
		if time.Now().After(deadline) {
			t.Fatal("export never completed")
		}
		step()
	}
	step()
	if !bytes.Equal(before, ed.Doc().PreviewBytes()) || tab.Dirty() || ed.Docs.InPlay() {
		t.Fatal("render mutated source or started Play")
	}
	paths, err := filepath.Glob(filepath.Join(dir, capture.Dir, "sequence-*.mkv"))
	if err != nil || len(paths) != 1 {
		shot("render-failed")
		t.Fatal(paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		if err = os.WriteFile(filepath.Join(out, "airlock.mkv"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	movie, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if movie.Frames() != 32 || movie.Samples() != 384000 || movie.Format() != (matroska.Format{Width: 480, Height: 270, Rate: 48000, Channels: 2}) {
		t.Fatal(movie.Frames(), movie.Samples(), movie.Format())
	}
	pcm := make([]int16, 2*48000)
	if _, err = movie.ReadPCM(pcm, 3*48000); err != nil {
		t.Fatal(err)
	}
	var peak int16
	for _, v := range pcm {
		peak = max(peak, v)
	}
	if peak < 16 {
		t.Fatal("silent archive")
	}
	frame := func(i int) image.Image {
		t.Helper()
		img, err := movie.Decode(i)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	start, middle, archive, end := frame(0), frame(6), frame(13), frame(31)
	green := func(img image.Image, x, y int) int { _, g, _, _ := img.At(x, y).RGBA(); return int(g >> 8) }
	if green(start, 300, 132) > 155 || green(end, 300, 132) < 180 || green(start, 224, 121) < 120 || green(middle, 224, 121) > 100 || green(start, 245, 133) > 100 || green(middle, 245, 133) < 120 {
		t.Fatal("missing camera cut, lever movement or open door")
	}
	// Check the bright disc, avoiding the door and the station's tiny status lamps.
	sun := func(img image.Image) int {
		lit := 0
		for y := 76; y < 105; y++ {
			for x := 274; x < 314; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if r > 222*257 && g > 180*257 && b > 95*257 {
					lit++
				}
			}
		}
		return lit
	}
	if during, after := sun(archive), sun(end); during < 350 || after > 20 {
		t.Fatalf("movie absent or retained after the clip, sun pixels %d → %d", during, after)
	}
	white := func(img image.Image) int {
		count := 0
		for y := 201; y < 269; y++ {
			for x := 0; x < 480; x++ {
				if green(img, x, y) > 188 {
					count++
				}
			}
		}
		return count
	}
	if white(archive) < 180 || white(start) > 12 || white(end) > 12 {
		t.Fatal("captions outside their cue or missing")
	}
	t.Logf("%d pictures, %d PCM pairs, peak %d", movie.Frames(), movie.Samples(), peak)

	// Keep the same unsaved bindings and change only the answer to the operator.
	click(i18n.Tr("editor.record.export", "Export range"))
	for range 8 + len(pathsByRole) {
		key(input.KeyTab)
	}
	key(input.KeyDown)
	shot("seal-route")
	key(input.KeyEnter)
	if ed.SequenceCapture == nil {
		shot("seal-failed")
		t.Fatal("seal export did not start")
	}
	deadline = time.Now().Add(45 * time.Second)
	for ed.SequenceCapture != nil {
		if time.Now().After(deadline) {
			t.Fatal("seal export never completed")
		}
		step()
	}
	step()
	after, err := filepath.Glob(filepath.Join(dir, capture.Dir, "sequence-*.mkv"))
	if err != nil || len(after) != 2 {
		shot("seal-failed")
		t.Fatal(after, err)
	}
	if after[0] != paths[0] {
		after[0], after[1] = after[1], after[0]
	}
	original, err := os.ReadFile(after[0])
	if err != nil || !bytes.Equal(original, data) {
		t.Fatal("replaced previous recording", err)
	}
	sealed, err := os.ReadFile(after[1])
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		if err = os.WriteFile(filepath.Join(out, "sealed.mkv"), sealed, 0600); err != nil {
			t.Fatal(err)
		}
	}
	other, err := matroska.Open(bytes.NewReader(sealed), int64(len(sealed)))
	if err != nil {
		t.Fatal(err)
	}
	if other.Frames() != movie.Frames() || other.Samples() != movie.Samples() || other.Duration() != movie.Duration() {
		t.Fatal("different timebase or extent")
	}
	last, err := other.Decode(other.FrameAt(other.Duration() - 1))
	if err != nil || green(last, 300, 132) > 155 {
		t.Fatal("second route opened door", err)
	}
	replay := make([]int16, len(pcm))
	if _, err = other.ReadPCM(replay, 3*48000); err != nil || !slices.Equal(replay, pcm) {
		t.Fatal("archive track was lost or played twice", err)
	}
	if !bytes.Equal(before, ed.Doc().PreviewBytes()) || tab.Dirty() || ed.Docs.InPlay() {
		t.Fatal("seal mutated source or started Play")
	}
	t.Logf("last frame green at the door, open=%d seal=%d", green(end, 300, 132), green(last, 300, 132))
}
