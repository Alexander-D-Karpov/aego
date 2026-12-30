//go:build !js && !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"bytes"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/scriptcomp"
	"go.akarpov.ru/aego/script/bytecode"
)

const snapshotProgram = `package game

script Task {
 signal Finish(n int)
 var Count int
 var Starts int
 func Ready() {
   Starts++
   Finish.Connect(Add)
   start Work()
 }
 func Update(dt float) {
   Count++
 }
 func Work() coroutine {
   c := start Timer()
   yield c
   Finish.Emit(100)
 }
 func Timer() coroutine {
   yield frames(12)
   yield wait(0.05)
 }
 func Add(n int) {
   Count += n
 }
}
`

func snapshotRig(t *testing.T, id uint64) (*rig, scene.NodeHandle) {
	t.Helper()
	return attachTask(t, newRig(t, snapshotProgram, 1), id)
}

func attachTask(t *testing.T, g *rig, id uint64) (*rig, scene.NodeHandle) {
	t.Helper()
	h := g.s.CreateWithID(g.s.Root(), "task", ids.NodeID{Hi: 1, Lo: id})
	sc := scene.Add[scriptcomp.ScriptComponent](g.s, h)
	sc.Attachments = []scriptcomp.Attachment{{TypeName: "game.Task", Enabled: true}}
	g.run(t)
	w := g.ctx.World
	w.SetService(ServiceID, g.rt)
	w.Random = rng.New(73)
	g.ctx.Time = w.Time
	g.ctx.Random = w.Random
	return g, h
}

func runTrajectory(g *rig, n int) []byte {
	var sums []byte
	w := g.ctx.World
	for range n {
		plan := w.Time.Begin(g.ctx.Dt)
		for range plan.Steps {
			g.ctx.Tick = w.Time.BeginTick()
		}
		w.Time.FinishTicks(plan.Steps)
		w.Random.Uint64()
		g.ctx.Frame = w.Time.Frame() - 1
		g.frame()
		sum, _ := w.StateDigest(rewind.NewHasher(), nil)
		sums = append(sums, sum[:]...)
	}
	return sums
}

func TestPortableRuntime(t *testing.T) {
	for _, mode := range []string{"debug", "release"} {
		for _, path := range []string{"direct", "nested"} {
			t.Run(mode+"/"+path, func(t *testing.T) {
				checkPortableRuntime(t, mode, path)
			})
		}
	}
}

func checkPortableRuntime(t *testing.T, mode, path string) {
	const child = "AEGO_TEST_SNAPSHOT_CHILD"
	source, tasks := snapshotProgram, 2
	if path == "direct" {
		tasks = 1
		source = strings.Replace(source, "c := start Timer()\n   yield c", "yield frames(12)\n   yield wait(0.05)", 1)
	}
	types, reg, compiled := compileWithSymbols(t, source, mode == "debug")
	code, decode := bytecode.Encode(compiled), bytecode.Decode
	if mode == "debug" {
		image, err := bytecode.EncodeDebug(compiled)
		if err != nil {
			t.Fatal(err)
		}
		code, decode = image, bytecode.DecodeDebug
	}
	mod, err := decode(code)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range mod.Functions {
		if (f.Symbols != nil) != (mode == "debug") {
			t.Fatalf("%s %s: unexpected debug information", mode, f.Name)
		}
	}
	key := sha256.Sum256(code)
	dir := os.Getenv(child)
	restore := dir != ""
	if !restore {
		dir = t.TempDir()
	}
	imageFile := filepath.Join(dir, "snapshot")
	traceFile := filepath.Join(dir, "trace")
	g, h := attachTask(t, linkRig(t, 1, types, reg, mod), 1)
	w := g.ctx.World
	if restore {
		raw, err := os.ReadFile(imageFile)
		if err != nil {
			t.Fatal(err)
		}
		damaged := bytes.Clone(raw)
		damaged[len(damaged)-1] ^= 1
		wrongKey := key
		wrongKey[0] ^= 1
		reject := func(identity [32]byte, data []byte) {
			t.Helper()
			world, cleanup, err := engine.RestoreWorld(identity, data, func() (*engine.World, func(), error) {
				t.Fatal("invalid snapshot reached world creation")
				return nil, nil, nil
			})
			if err == nil || world != nil || cleanup != nil {
				t.Fatalf("invalid snapshot accepted: %v", err)
			}
		}
		reject(key, damaged)
		reject(wrongKey, raw)
		_, close, err := engine.RestoreWorld(key, raw, func() (*engine.World, func(), error) { return w, g.rt.Close, nil })
		if err != nil {
			t.Fatal(err)
		}
		defer close()
	} else {
		defer g.rt.Close()
		runTrajectory(g, 6)
		raw, err := w.CaptureWorld(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(imageFile, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if w.Time.Frame() != 6 || g.field(t, h, "game.Task", "Count").Int() != 6 || g.rt.m.Stats().Coroutines != tasks {
		t.Fatalf("expected %d suspended tasks on frame six", tasks)
	}
	trace := runTrajectory(g, 24)
	if starts, count := g.field(t, h, "game.Task", "Starts").Int(), g.field(t, h, "game.Task", "Count").Int(); starts != 1 || count != 130 || g.rt.m.Stats().Coroutines != 0 {
		t.Fatalf("ready %d, counter %d, stats %+v", starts, count, g.rt.m.Stats())
	}
	if restore {
		want, err := os.ReadFile(traceFile)
		if err != nil || !bytes.Equal(trace, want) {
			t.Fatalf("restored trajectory differs: %v", err)
		}
		t.Log("rejected invalid snapshots and matched all 24 restored frames")
		return
	}
	if err := os.WriteFile(traceFile, trace, 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("snapshot %s/%s/source checked", mode, path)
	cmd := exec.CommandContext(t.Context(), exe, "-test.v", "-test.run=^TestPortableRuntime$/^"+mode+"$/^"+path+"$")
	cmd.Env = append(os.Environ(), child+"="+dir)
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("rejected invalid snapshots and matched all 24 restored frames")) {
		t.Fatalf("fresh process: %v\n%s", err, out)
	}
	t.Logf("snapshot %s/%s/corrupt checked", mode, path)
	t.Logf("snapshot %s/%s/restore checked", mode, path)
}

func TestSnapshotRejectsWrongNodeAndBadSubscriber(t *testing.T) {
	src, _ := snapshotRig(t, 1)
	defer src.rt.Close()
	runTrajectory(src, 6)
	raw, err := src.rt.SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := snapshotRig(t, 2)
	defer other.rt.Close()
	if _, err := other.rt.PrepareRestore(raw); err == nil {
		t.Fatal("accepted a different node with the same name and slot")
	}
	dst, _ := snapshotRig(t, 1)
	defer dst.rt.Close()
	before, _ := dst.ctx.World.StateDigest(rewind.NewHasher(), nil)
	for n := 0; n < len(raw); n++ {
		if _, err := dst.rt.PrepareRestore(raw[:n]); err == nil {
			t.Fatalf("accepted prefix %d", n)
		}
	}
	raw[len(raw)-1] = 255
	if _, err := dst.rt.PrepareRestore(raw); err == nil {
		t.Fatal("accepted nonexistent method")
	}
	after, _ := dst.ctx.World.StateDigest(rewind.NewHasher(), nil)
	if before != after {
		t.Fatal("failed preparation changed live state")
	}
}
