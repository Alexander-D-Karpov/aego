//go:build !js && !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"bytes"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/scriptcomp"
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
	g := newRig(t, snapshotProgram, 1)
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
	const child = "AEGO_TEST_SNAPSHOT_CHILD"
	key := sha256.Sum256([]byte(snapshotProgram))
	dir := os.Getenv(child)
	restore := dir != ""
	if !restore {
		dir = t.TempDir()
	}
	imageFile := filepath.Join(dir, "snapshot")
	traceFile := filepath.Join(dir, "trace")
	g, h := snapshotRig(t, 1)
	w := g.ctx.World
	if restore {
		raw, err := os.ReadFile(imageFile)
		if err != nil {
			t.Fatal(err)
		}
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
	if w.Time.Frame() != 6 || g.field(t, h, "game.Task", "Count").Int() != 6 || g.rt.m.Stats().Coroutines != 2 {
		t.Fatal("did not start with two suspended tasks on frame six")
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
		return
	}
	if err := os.WriteFile(traceFile, trace, 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestPortableRuntime$")
	cmd.Env = append(os.Environ(), child+"="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fresh process: %v\n%s", err, out)
	}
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
