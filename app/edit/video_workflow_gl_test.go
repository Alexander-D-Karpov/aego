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

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/project"
)

func TestVideoDocumentNative(t *testing.T) {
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
	const path = "assets/monitor.mkv"
	file := filepath.Join(dir, path)
	b := matroska.NewBuffer(4 << 20)
	writer, err := matroska.NewWriter(b, matroska.Format{Width: 320, Height: 180, Rate: 48000, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for i := range 30 {
		for y := range 180 {
			for x := range 320 {
				pos := y*img.Stride + x*4
				col := [3]byte{24, 48, 72}
				if y < 90 {
					col = [3]byte{20, 167, 188}
				} else if x > 160 {
					col = [3]byte{90, 84, 186}
				}
				if x >= 18+i*9 && x < 45+i*9 && y > 36 && y < 148 {
					col = [3]byte{246, 152, 37}
				}
				copy(img.Pix[pos:pos+3], col[:])
				img.Pix[pos+3] = 255
			}
		}
		if err = writer.Frame(int64(i)*matroska.Second/30, img); err != nil {
			t.Fatal(err)
		}
		pcm := make([]int16, 1600)
		pcm[0] = 1000
		if err = writer.Audio(pcm); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(matroska.Second); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, b.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1600, Height: 960, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	frame := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal("stopped", s.Engine.Err())
		}
	}
	for range 5 {
		frame()
	}
	id, ok := s.Pipeline.Lookup(path)
	if !ok {
		t.Fatal("clip was not imported")
	}
	ed := s.App.Context()
	doc, err := ed.OpenAsset(id)
	if err != nil || doc == nil || doc.Kind != asset.ArtVideo || doc.Icon != "file.video" || doc.Metadata == nil {
		t.Fatal("document", err, doc)
	}
	for range 12 {
		frame()
	}
	panel, ok := s.App.Workspace().Tree.PanelRect("asset.document/" + id.String())
	if !ok {
		t.Fatal("no video panel")
	}
	var pic *image.RGBA
	s.Engine.CaptureFrame(func(m *image.RGBA, e error) { pic, err = m, e })
	frame()
	if err != nil || pic == nil {
		t.Fatal("no video frame", err)
	}
	if dir := os.Getenv("AEGO_SCREEN_SHOTS"); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "viewer.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, pic)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal("screenshot", err, closeErr)
		}
	}
	var top, bottom int
	for y := int(panel.Y); y < int(panel.Y+panel.H); y++ {
		for x := int(panel.X); x < int(panel.X+panel.W); x++ {
			c := pic.RGBAAt(x, y)
			if c.R < 50 && c.G > 145 && c.G < 186 && c.B > 165 && c.B < 210 {
				top++
			}
			if c.R > 68 && c.R < 110 && c.G > 64 && c.G < 104 && c.B > 166 && c.B < 206 {
				bottom++
			}
		}
	}
	if top < 10000 || bottom < 5000 {
		t.Fatalf("movie pixels missing %d/%d", top, bottom)
	}
	ui := ed.UI
	click := func(label string) {
		t.Helper()
		for _, item := range s.App.UIList().TestDrawnItems(mathx.Rect{W: ui.Size().X, H: ui.Size().Y}, ui.Font(), label, 0, 0) {
			pt := item.Bounds.Center()
			if item.Text == label && item.Clip.Contains(pt) && panel.Contains(pt) {
				interopClick(t, s, pt.X, pt.Y)
				frame()
				return
			}
		}
		t.Fatalf("missing video control %q", label)
	}
	click(i18n.Tr("editor.sequence.next_frame", "Next frame"))
	click(i18n.Tr("editor.sequence.next_frame", "Next frame"))
	click(i18n.Tr("editor.sequence.prev_frame", "Previous frame"))
	if doc.Dirty() || doc.CanUndo() {
		t.Fatal("stepping frames edited video metadata")
	}
	click(i18n.Tr("editor.video.in", "Set In"))
	click(i18n.Tr("editor.video.poster", "Set poster"))
	click(i18n.Tr("editor.video.loop", "Loop"))
	if !doc.Dirty() {
		t.Fatal("video settings not dirty")
	}
	if err = ed.Docs.SaveAsset(doc); err != nil || doc.Dirty() {
		t.Fatal("save", err)
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		frame()
	}
	doc, err = ed.OpenAsset(id)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		frame()
	}
	meta, err := asset.ParseSourceMeta(doc.Metadata.Code.Bytes(), path+".meta")
	if err != nil || meta.Settings.Int("poster", 0) != 1 || meta.Settings["inNS"].Int != matroska.Second/30 || !meta.Settings.Bool("loop", false) {
		t.Fatal("settings", err, meta)
	}
	if raw, err := os.ReadFile(file); err != nil || !bytes.Equal(raw, b.Bytes()) {
		t.Fatal("changed movie", err)
	}
}
