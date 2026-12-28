//go:build !js && !aego_runtime && !aego_try && !aego_playground

package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/scripting/systems"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/reload"
	"go.akarpov.ru/aego/script/runtime"
)

type pulseRecord struct {
	Frames [][32]byte
	Marks  map[string]int
	Images map[string][]byte
}

type pulseHost struct {
	game    *run.App
	player  *engine.Engine
	modules []*bytecode.Module
	source  []byte
	key     [32]byte
}

func openPulse(t *testing.T, root string) *pulseHost {
	t.Helper()
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	game, err := run.Open(p, run.Config{Headless: true, NoProfile: true, Seed: 73, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(game.Close)
	player, err := engine.NewBuilder(engine.Config{Headless: true, AppID: "pulse-test", ResRoot: root, UserRoot: t.TempDir()}).WithLogger(log.Nop()).WithPlatform(headless.New(headless.Options{})).Use(systems.New()).Build()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { player.Close() })
	g := game.Workspace.Committed()
	host := &pulseHost{game: game, player: player, modules: reload.NewProgram(g.ID, g.Modules, g.Hashes).Ordered()}
	var ok bool
	if host.source, ok = game.Loader.Scene(p.MainScene); !ok {
		t.Fatal("source unavailable")
	}
	host.key = host.identity()
	return host
}

func (p *pulseHost) identity() [32]byte {
	h := rewind.NewHasher()
	h.String(engine.Version)
	h.Bytes(p.source)
	for _, m := range p.modules {
		h.Bytes(bytecode.Encode(m))
	}
	return h.Sum()
}

// This isolated world owns only Pulse, its authored scene, the clock and the RNG.
func (p *pulseHost) create() (*engine.World, func(), error) {
	s, _, err := sceneio.Load(p.source, "main.aescene", p.game.Types, p.game.Loader, sceneio.LoadOptions{KeepIDs: true, Strict: true})
	if err != nil {
		return nil, nil, err
	}
	s.Flush()
	s.UpdateTransforms()
	poses, err := scene.NewPoseSnapshot(s)
	if err != nil {
		return nil, nil, err
	}
	w := engine.NewWorld("Pulse")
	w.Random = rng.New(73)
	w.Input = &input.State{}
	w.Time.Configure(p.player.TimeConfig())
	w.SetService(scene.ServiceID, s)
	if err := w.SetSnapshotCodec(scene.ServiceID, poses); err != nil {
		return nil, nil, err
	}
	r := runtime.New(runtime.Options{Bindings: p.game.Bindings, Schema: p.game.Types.Schema()})
	if err := r.Link(p.modules); err != nil {
		return nil, r.Close, err
	}
	if err := r.Instantiate(s); err != nil {
		return nil, r.Close, err
	}
	w.SetService(runtime.ServiceID, r)
	return w, r.Close, nil
}

func pulseState(t *testing.T, w *engine.World, frame int) ([32]byte, int) {
	t.Helper()
	s, _ := engine.ServiceOf[*scene.Scene](w, scene.ServiceID)
	r, _ := engine.ServiceOf[*runtime.Runtime](w, runtime.ServiceID)
	node := s.Find(s.Root(), "Sprite")
	iid, ok := r.InstanceOf(node, "scriptreload.demo.Pulse")
	if !ok {
		t.Fatal("missing Pulse")
	}
	ticks, ok := r.Field(iid, "ticks")
	if !ok || int(ticks.Int()) != frame || w.Time.Frame() != uint64(frame) {
		t.Fatalf("frame %d, Pulse %d, time %d", frame, ticks.Int(), w.Time.Frame())
	}
	peaks, ok := r.Field(iid, "peaks")
	if !ok {
		t.Fatal("missing peaks")
	}
	sum, _ := w.StateDigest(rewind.NewHasher(), nil)
	return sum, int(peaks.Int())
}

func (p *pulseHost) advance(w *engine.World, fps int) {
	p.player.TickWorld(w, engine.ScopePlay, 1/float64(fps))
	s, _ := engine.ServiceOf[*scene.Scene](w, scene.ServiceID)
	s.Flush()
	s.UpdateTransforms()
}

func (p *pulseHost) record(t *testing.T, fps int) pulseRecord {
	w, close, err := p.create()
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	end := fps * 3
	data := pulseRecord{Frames: make([][32]byte, end+1), Marks: map[string]int{"start": 0, "early": fps / 2, "late": end - 2}, Images: map[string][]byte{}}
	previous := 0
	for i := 0; i <= end; i++ {
		if i > 0 {
			p.advance(w, fps)
		}
		state, peaks := pulseState(t, w, i)
		data.Frames[i] = state
		if peaks != previous {
			if peaks != 1 || i <= fps {
				t.Fatal("unexpected peak", i, peaks)
			}
			data.Marks["pre-event"] = i - 1
			data.Marks["post-event"] = i
			previous = peaks
		}
	}
	if previous != 1 {
		t.Fatal("no pulse")
	}
	original, close2, err := p.create()
	if err != nil {
		t.Fatal(err)
	}
	defer close2()
	for i := 0; i <= end; i++ {
		if i > 0 {
			p.advance(original, fps)
		}
		for mark, n := range data.Marks {
			if n == i {
				image, err := original.CaptureWorld(p.key)
				if err != nil {
					t.Fatal(mark, err)
				}
				data.Images[mark] = image
			}
		}
		if sum, _ := pulseState(t, original, i); sum != data.Frames[i] {
			t.Fatal("capture changed state", i)
		}
	}
	return data
}

func (p *pulseHost) check(t *testing.T, data pulseRecord, fps int) {
	t.Helper()
	if len(data.Images) != 5 || len(data.Frames) != fps*3+1 {
		t.Fatal("incomplete recording")
	}
	p.rejectIncomplete(t, fps, data.Images["pre-event"])
	for _, mark := range []string{"start", "early", "pre-event", "post-event", "late"} {
		raw := data.Images[mark]
		start := data.Marks[mark]
		w, close, err := engine.RestoreWorld(p.key, raw, p.create)
		if err != nil {
			t.Fatal(mark, start, err)
		}
		for i := start; i < len(data.Frames); i++ {
			if i > start {
				p.advance(w, fps)
			}
			sum, peaks := pulseState(t, w, i)
			if sum != data.Frames[i] || peaks != boolInt(i >= data.Marks["post-event"]) {
				t.Fatal("continuation", mark, start, i, peaks)
			}
		}
		close()
		t.Logf("%s fps=%d start=%d end=%d snapshot=%x", mark, fps, start, len(data.Frames)-1, sha256.Sum256(raw))
	}
}

func (p *pulseHost) rejectIncomplete(t *testing.T, fps int, raw []byte) {
	t.Helper()
	live, release, err := p.create()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	p.advance(live, fps)
	before, _ := pulseState(t, live, 1)
	missing := *p
	missing.modules = nil
	bad := bytes.Clone(raw)
	bad[len(bad)-sha256.Size-1] ^= 1
	for _, tc := range []struct {
		name, reason string
		key          [32]byte
		image        []byte
		stage        bool
	}{
		{"package", "incompatible program or content", missing.identity(), raw, false},
		{"corrupt", "checksum mismatch", p.key, bad, false},
		{"missing-codec", "codec and state hash for " + scene.ServiceID, p.key, raw, true},
	} {
		built, disposed := 0, 0
		world, close, err := engine.RestoreWorld(tc.key, tc.image, func() (*engine.World, func(), error) {
			built++
			w, dispose, err := p.create()
			if err != nil {
				return nil, dispose, err
			}
			s, _ := engine.ServiceOf[*scene.Scene](w, scene.ServiceID)
			w.SetService(scene.ServiceID, s)
			return w, func() { disposed++; dispose() }, nil
		})
		if err == nil || !strings.Contains(err.Error(), tc.reason) || close != nil || world != nil || built != boolInt(tc.stage) || disposed != built {
			t.Fatal(tc.name, err, built, disposed)
		}
		if after, _ := pulseState(t, live, 1); after != before {
			t.Fatal(tc.name, "live state changed")
		}
		t.Log(tc.name, err)
	}
	p.advance(live, fps)
	pulseState(t, live, 2)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestPortablePulse(t *testing.T) {
	const child = "AEGO_TEST_PULSE_PATH"
	if dir := os.Getenv(child); dir != "" {
		raw, err := os.ReadFile(filepath.Join(dir, "recording.json"))
		if err != nil {
			t.Fatal(err)
		}
		var data pulseRecord
		if err = json.Unmarshal(raw, &data); err != nil {
			t.Fatal(err)
		}
		fps, err := strconv.Atoi(os.Getenv("AEGO_TEST_PULSE_FPS"))
		if err != nil {
			t.Fatal(err)
		}
		openPulse(t, os.Getenv("AEGO_TEST_PULSE_ROOT")).check(t, data, fps)
		return
	}
	for _, fps := range []int{30, 60, 144} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			root := copyExample(t, "scriptreload")
			var data pulseRecord
			if !t.Run("same-process", func(t *testing.T) {
				player := openPulse(t, root)
				data = player.record(t, fps)
				player.check(t, data, fps)
			}) {
				return
			}
			t.Run("fresh-process", func(t *testing.T) {
				dir := t.TempDir()
				raw, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, "recording.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(exe, "-test.run=^TestPortablePulse$", "-test.v")
				cmd.Env = append(os.Environ(), child+"="+dir, "AEGO_TEST_PULSE_ROOT="+root, "AEGO_TEST_PULSE_FPS="+strconv.Itoa(fps))
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v\n%s", err, out)
				} else {
					t.Logf("fresh: %s", out)
				}
			})
		})
	}
}
