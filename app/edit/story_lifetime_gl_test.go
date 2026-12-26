//go:build aego_story_profile && aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestStoryPlayLifetimes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s, dir := openRecordingProject(t)
	defer s.Close()
	step := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal(s.Engine.Err())
		}
	}
	for range 6 {
		step()
	}
	ed, pc := s.App.Context(), s.App.Play()
	ws := s.App.Workspace()
	ws.Show(workspace.Game)
	ws.Focus(workspace.Game)
	step()
	doc := ed.Docs.Find("scenes/main.aescene")
	initial := sceneio.Save(doc.Scene())
	cursor := doc.History.Cursor()
	reporter, ok := ed.Renderer.Device().(gpu.ResourceReporter)
	if !ok {
		t.Fatal("missing GPU telemetry")
	}
	mixer := audio.ModuleOf(s.Engine).Mixer()
	if mixer == nil {
		t.Fatal("missing mixer")
	}
	movie, err := ids.ParseAssetID("1529ebb1b87f47ef9a223f479723fc71")
	if err != nil {
		t.Fatal(err)
	}
	var gpuBase gpu.ResourceStats
	var base int
	for cycle := 0; cycle <= 100; cycle++ {
		if err := pc.Start(doc); err != nil {
			t.Fatal("start", cycle, err)
		}
		world := pc.World()
		story := narrative.Of(world)
		ui := gameui.Of(world)
		sc := pc.Scene()
		owner := sc.Find(sc.Root(), "Receiver")
		if story == nil || ui == nil || owner.IsZero() {
			t.Fatal("missing live world", cycle)
		}
		step()
		screen := ui.Open(owner)
		run, err := story.PlayVideo(owner, owner, "Feed", movie)
		if err != nil {
			t.Fatal("play", cycle, err)
		}
		until := time.Now().Add(5 * time.Second)
		for {
			if err := ui.SetFlag(screen, "footage", true); err != nil {
				t.Fatal("monitor", err)
			}
			step()
			picture, _ := story.VideoFrame(owner, "Feed")
			if picture != nil && picture.Bounds().Dx() > 0 && reporter.ResourceStats().Textures > gpuBase.Textures {
				break
			}
			if time.Now().After(until) {
				t.Fatal("no live frame", cycle, story.Profile(), reporter.ResourceStats())
			}
		}
		if !story.ControlVideo(owner, run, "release", 0) {
			t.Fatal("release", cycle)
		}
		if _, err := story.PlayVideo(owner, owner, "Feed", movie); err != nil {
			t.Fatal("prepare", err)
		}
		pc.SetCapture(true, mathx.Vec2{}, mathx.V2(1280, 720))
		if !pc.Captured() {
			t.Fatal("no capture")
		}
		pc.Stop()
		if pc.World() != nil || pc.Scene() != nil || pc.Captured() || narrative.Of(world) != nil || gameui.Of(world) != nil {
			t.Fatal("world or capture retained", cycle)
		}
		if p := ui.Profile(); p.Screens+p.Elements+p.Listeners+p.Links+p.Sources+p.Pages != 0 {
			t.Fatal("UI still attached", cycle, p)
		}
		if st := story.Profile(); len(st.Dialogues)+len(st.Sequences)+len(st.Videos) != 0 {
			t.Fatal("movie or dialogue retained", cycle, st)
		}
		for range 3 {
			step()
		}
		until = time.Now().Add(time.Second)
		for mixer.Active() != 0 && time.Now().Before(until) {
			time.Sleep(time.Millisecond)
			step()
		}
		if mixer.Active() != 0 {
			t.Fatal("voices retained", cycle, mixer.Active())
		}
		got := reporter.ResourceStats()
		if cycle == 0 {
			gpuBase = got
			base = runtime.NumGoroutine()
			continue
		}
		if got.Buffers > gpuBase.Buffers || got.Textures > gpuBase.Textures || got.Samplers > gpuBase.Samplers || got.Shaders > gpuBase.Shaders || got.Pipelines > gpuBase.Pipelines || got.Framebuffers > gpuBase.Framebuffers || got.TextureStorageBytes > gpuBase.TextureStorageBytes || got.PendingCompiles != 0 {
			t.Fatalf("cycle %d retained resources warm=%+v now=%+v", cycle, gpuBase, got)
		}
	}
	until := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > base && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > base {
		t.Fatalf("goroutines %d -> %d", base, n)
	}
	if doc.Dirty() || doc.History.Cursor() != cursor || !bytes.Equal(initial, sceneio.Save(doc.Scene())) {
		t.Fatal("modified source document")
	}
	if err := filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".tmp") || strings.HasSuffix(p, ".partial") || strings.HasSuffix(p, ".part") {
			t.Error("temporary file left behind", p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("cycles=100 voices=%d goroutines=%d->%d gpu=%+v->%+v", mixer.Active(), base, runtime.NumGoroutine(), gpuBase, reporter.ResourceStats())
}
