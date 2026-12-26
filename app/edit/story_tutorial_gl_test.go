//go:build aego_story_downloads && aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
	"go.akarpov.ru/aego/project"
)

func TestStoryTutorialViewer(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	out := os.Getenv("AEGO_TUTORIAL_OUT")
	if !filepath.IsAbs(out) {
		t.Fatal("missing tutorial directory")
	}
	root := t.TempDir()
	for _, name := range []string{"assets", "scenes", "scripts"} {
		if err := os.CopyFS(filepath.Join(root, name), os.DirFS(filepath.Join(out, "beacon", name))); err != nil {
			t.Fatal(err)
		}
	}
	interopWrite(t, filepath.Join(root, "project.aego"), interopRead(t, filepath.Join(out, "beacon", "project.aego")))
	const rel = "assets/first-call.mkv"
	data := interopRead(t, filepath.Join(out, "movie", "movie.mkv"))
	film, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f := film.Format()
	if f.Width != 1280 || f.Height != 720 || f.Channels != 2 || film.Duration() != 17*matroska.Second || film.Samples() != int64(f.Rate)*17 || film.Frames() < 3 {
		t.Fatal(f, film.Frames(), film.Samples())
	}
	interopWrite(t, filepath.Join(root, rel), data)
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1600, Height: 960, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	step := func() { t.Helper(); interopStep(t, s) }
	for range 5 {
		step()
	}
	id, ok := s.Pipeline.Lookup(rel)
	if !ok {
		t.Fatal("recorded movie was not imported")
	}
	ed := s.App.Context()
	doc, err := ed.OpenAsset(id)
	if err != nil || doc == nil || doc.Kind != asset.ArtVideo || doc.Icon != "file.video" {
		t.Fatal("wrong viewer", err)
	}
	for range 5 {
		step()
	}
	panel := interopMaximize(t, s, "asset.document/"+id.String())
	size := ed.UI.Size()
	screen := mathx.Rect{W: size.X, H: size.Y}
	locate := func(prefix string) (string, mathx.Vec2) {
		t.Helper()
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			step()
			for _, item := range s.App.UIList().TestDrawnItems(screen, ed.UI.Font(), prefix, 0, 0) {
				pt := item.Bounds.Center()
				if (prefix == "#" || item.Text == prefix) && item.Clip.Contains(pt) && panel.Contains(pt) {
					return item.Text, pt
				}
			}
		}
		interopShot(t, s, filepath.Join(out, "missing.png"))
		t.Fatalf("missing control %q", prefix)
		return "", mathx.Vec2{}
	}
	click := func(label string) {
		t.Helper()
		_, pt := locate(label)
		interopClick(t, s, pt.X, pt.Y)
	}
	show := func(name string, index int) {
		t.Helper()
		label := fmt.Sprintf("#%d", index+1)
		if current, _ := locate("#"); current != label {
			click("#")
			interopKey(t, s, input.KeyA, true)
			if !sdl.TestTextInput(fmt.Sprint(index + 1)) {
				t.Fatal("frame input")
			}
			step()
			interopKey(t, s, input.KeyEnter, false)
			locate(label)
		}
		expected, err := film.Decode(index)
		if err != nil {
			t.Fatal(err)
		}
		var shot *image.RGBA
		var area mathx.Rect
		best := math.Inf(1)
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			s.Engine.CaptureFrame(func(img *image.RGBA, e error) { shot, err = img, e })
			step()
			if err != nil || shot == nil {
				t.Fatal("capture", err)
			}
			for _, item := range s.App.UIList().TestDrawnItems(screen, ed.UI.Font(), "", f.Width, f.Height) {
				if item.Bounds.W > 600 && panel.Contains(item.Bounds.Center()) {
					area = item.Bounds
				}
			}
			if area.W == 0 {
				continue
			}
			best = tutorialPictureError(shot, area, expected)
			if best < 9 {
				break
			}
		}
		if shot == nil {
			t.Fatal("no frame")
		}
		var pngBytes bytes.Buffer
		if err = png.Encode(&pngBytes, shot); err != nil {
			t.Fatal(err)
		}
		interopWrite(t, filepath.Join(out, name+".png"), pngBytes.Bytes())
		current, _ := locate("#")
		if current != label || best >= 9 {
			t.Fatalf("%s want %s, saw %s, picture %v error %.2f", name, label, current, area, best)
		}
		t.Logf("viewer %s frame %d error %.3f", name, index+1, best)
	}
	show("first", 0)
	click(i18n.Tr("editor.video.play", "Play"))
	mixer := audio.ModuleOf(s.Engine)
	if mixer == nil {
		t.Fatal("missing mixer")
	}
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		step()
		if at, live := mixer.PreviewPosition(); live && at > 0.1 && mixer.PreviewClip() == id {
			break
		}
	}
	if at, live := mixer.PreviewPosition(); !live || at <= 0.1 || mixer.PreviewClip() != id {
		t.Fatal("preview did not play the imported audio", at, live)
	}
	click(i18n.Tr("editor.video.pause", "Pause"))
	show("flare", film.FrameAt(6500_000_000))
	show("last", film.Frames()-1)
	if doc.Dirty() || doc.CanUndo() {
		t.Fatal("seeking changed the recording")
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	step()
	if _, live := mixer.PreviewPosition(); live || !bytes.Equal(data, interopRead(t, filepath.Join(root, rel))) {
		t.Fatal("audio or media changed on close")
	}
}

func tutorialPictureError(shot *image.RGBA, area mathx.Rect, expected image.Image) float64 {
	var delta float64
	sz := expected.Bounds().Size()
	const cols, rows = 96, 54
	for y := range rows {
		for x := range cols {
			u, v := (float32(x)+0.5)/cols, (float32(y)+0.5)/rows
			actual := shot.RGBAAt(int(area.X+u*area.W), int(area.Y+v*area.H))
			r, g, b, _ := expected.At(int(u*float32(sz.X)), int(v*float32(sz.Y))).RGBA()
			delta += math.Abs(float64(actual.R)-float64(r>>8)) + math.Abs(float64(actual.G)-float64(g>>8)) + math.Abs(float64(actual.B)-float64(b>>8))
		}
	}
	return delta / (3 * cols * rows)
}
