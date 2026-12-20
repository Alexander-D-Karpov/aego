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

	"aego/core/log"
	"aego/core/mathx"
	"aego/editor/core/capture"
	"aego/editor/core/workspace"
	"aego/engine/i18n"
	"aego/format/matroska"
	"aego/modules/gameui"
	"aego/project"
)

func TestGameRecordingNative(t *testing.T) {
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
	button(1)
	for range 3 {
		step()
	}
	button(1)
	for range 8 {
		step()
	}
	button(2)
	data = latest("mkv", 1)
	movie, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if movie.Frames() < 2 || movie.Samples() < 1 || movie.Format().Channels != 2 {
		t.Fatal(movie.Frames(), movie.Samples(), movie.Format())
	}
	if out != "" {
		if err = os.WriteFile(filepath.Join(out, "game.mkv"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%+v, %d frames, %d PCM pairs", movie.Format(), movie.Frames(), movie.Samples())
}
