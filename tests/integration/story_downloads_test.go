//go:build aego_story_downloads

package integration

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
)

func TestStoryBrowserDownloads(t *testing.T) {
	dest := os.Getenv("AEGO_STORY_DOWNLOADS")
	if dest == "" {
		t.Fatal("run make story-try to produce browser downloads")
	}
	for _, browser := range []string{"chromium", "firefox"} {
		for _, lang := range []string{"en", "ru"} {
			t.Run(browser+"/"+lang, func(t *testing.T) {
				dir := filepath.Join(dest, browser, lang)
				for _, lesson := range []string{"original", "dialogue", "line", "sequence", "mix", "music", "video", "record"} {
					t.Run(lesson, func(t *testing.T) {
						isolatedReadingProfile(t)
						if lesson == "record" {
							verifyStoryCapture(t, dir)
						}
						runStoryDownload(t, dir, lesson)
					})
				}
			})
		}
	}
}
func verifyStoryCapture(t *testing.T, dest string) {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	shot, err := png.Decode(bytes.NewReader(read("still.png")))
	if err != nil || shot.Bounds().Dx() != 320 {
		t.Fatal(err)
	}
	var samples []int16
	for _, mode := range []string{"hud.mkv", "clean.mkv"} {
		b := read(mode)
		m, err := matroska.Open(bytes.NewReader(b), int64(len(b)))
		if err != nil || m.Frames() != 72 || m.Samples() != 144000 || m.Duration() != 3*matroska.Second {
			t.Fatal(mode, err)
		}
		pcm := make([]int16, m.Samples())
		if _, err := m.ReadPCM(pcm, 0); err != nil {
			t.Fatal(err)
		}
		peak := int16(0)
		for i, v := range pcm {
			peak = max(peak, v)
			if samples != nil && samples[i] != v {
				t.Fatal("audio changed with HUD", i)
			}
		}
		if peak < 256 {
			t.Fatal("silent recording", mode)
		}
		samples = pcm
		for i := range m.Frames() {
			img, err := m.Decode(i)
			if err != nil {
				t.Fatal(i, err)
			}
			r, g, _, _ := img.At(20, 18).RGBA()
			if (r > g+12000) != (mode == "hud.mkv") {
				t.Fatal(mode, i, r, g)
			}
		}
	}
}
func TestStoryTutorialDownload(t *testing.T) {
	dest, out := os.Getenv("AEGO_STORY_DOWNLOADS"), os.Getenv("AEGO_TUTORIAL_OUT")
	if dest == "" || !filepath.IsAbs(out) {
		t.Fatal("expected browser downloads and an absolute output directory")
	}
	isolatedReadingProfile(t)
	src := unpackStory(t, filepath.Join(dest, "chromium", "en"), "original")
	dir := filepath.Join(out, "beacon")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	receiver, main := recreateStory(t, dir, src)
	if t.Failed() {
		return
	}
	b, err := json.Marshal(map[string]string{"receiver": receiver, "main": main})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(out, "tutorial.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func unpackStory(t *testing.T, dest, lesson string) string {
	t.Helper()
	root := t.TempDir()
	src, err := zip.OpenReader(filepath.Join(dest, lesson+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	var total uint64
	for _, file := range src.File {
		if !fs.ValidPath(file.Name) || !filepath.IsLocal(file.Name) || file.UncompressedSize64 > 32<<20 || total > 32<<20-file.UncompressedSize64 {
			t.Fatal(file.Name)
		}
		total += file.UncompressedSize64
		p := filepath.Join(root, file.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(io.LimitReader(r, 32<<20))
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runStoryDownload(t *testing.T, dest, lesson string) {
	t.Helper()
	app := openAt(t, unpackStory(t, dest, lesson))
	app.Engine.SetService(persistence.StoreID, save.NewMemoryStore())
	for range 340 {
		if !app.Engine.Step(app.Driver()) {
			t.Fatal(app.Engine.Err())
		}
		if len(app.Scripts.Faults()) > 0 {
			t.Fatal(app.Scripts.Faults())
		}
	}
	w := app.Engine.MainWorld()
	switch lesson {
	case "dialogue", "sequence", "video", "record":
		v, ok := savegame.Of(w).Global("gateOpen")
		if !ok || !v.Bool {
			t.Fatal("download did not open gate", ok, v)
		}
		if lesson == "sequence" {
			n, _ := savegame.Of(w).Global("rewardCount")
			if n.Int != 1 {
				t.Fatal("skip failed", n)
			}
		}
	case "line":
		id, _ := ids.ParseAssetID("15000000000000000000000000000005")
		f, ok := narrative.Of(w).Observe(id, 0)
		if !ok || f.State.Node != "power" {
			t.Fatal("missing call", f.State.Node)
		}
	case "music", "original":
		want := "alarm"
		if lesson == "original" {
			want = "watch"
		}
		if status := audio.Of(w).MusicStatus(); status.Section != want {
			t.Fatal(status)
		}
	case "mix":
		if app.Scene.Find(app.Scene.Root(), "Listener").IsZero() {
			t.Fatal("missing audio listener")
		}
	}
}
