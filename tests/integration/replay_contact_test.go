//go:build !js && !aego_runtime && !aego_try && !aego_playground

package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/physics/systems"
	"go.akarpov.ru/aego/modules/tween"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/vm"
)

const impactScript = `package demo

import (
    "aego/anim"
    "aego/physics"
    "aego/timer"
)

script Impact {
    var shared []int
    var alias []int
    var sequence int
    var observed int
    var cue Connection

    func Ready() {
        shared = append(shared, 4)
        alias = shared
        cue = node.Get<AnimationPlayer>().Event.Connect(OnCue)
        start Delayed()
    }

    func OnCollisionEnter(other NodeRef, contact physics.Contact) {
        if other.Name() == "Floor" {
            sequence = sequence*10 + 1
        }
    }

    func Delayed() coroutine {
        yield timer.Start(0.5)
        alias[0] += 3
        observed = shared[0]
        sequence = sequence*10 + 2
        yield frames(2)
        sequence = sequence*10 + 3
    }

    func OnCue(id int, payload float) {
        if anim.EventName(id) == "Hit" && payload == 5 {
            shared[0] += 5
            observed = alias[0]
            sequence = sequence*10 + 4
        }
    }
}
`

func impactProject(t *testing.T) string {
	t.Helper()
	dir := copyExample(t, "scriptreload")
	write := func(file, data string) {
		name := filepath.Join(dir, file)
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := os.ReadFile(filepath.Join(dir, project.FileName))
	if err != nil {
		t.Fatal(err)
	}
	write(project.FileName, string(bytes.Replace(cfg, []byte("project version=1 {"), []byte(`project version=1 {
    animation { event "Hit" payload=float {} }`), 1)))
	write("scripts/demo/pulse.aes", impactScript)
	write("assets/impact.aeanim", `anim version=1 length=1 {
    track prop="SpriteRenderer.size" kind=vec2 {
        key t=0 v=[1,1] interp=linear {}
        key t=1 v=[1,2] {}
    }
    event t=0.8 name="Hit" payload=5 {}
}`)
	write("assets/impact.aeanim.meta", `meta version=1 {
    id="a0a10000000000000000000000000005"
    importer="animclip"
    importerVersion=1
    settings {}
}`)
	write("scenes/main.aescene", `scene version=1 {
    node "596788f131cb665f0d553c1ac394e093" name="Floor" {
        transform { position=[0,1] }
        component "physics.Body2D" { type=static }
        component "physics.BoxCollider2D" { size=[6,1] }
    }
    node "2b22706a650e6959095f9aa6a172cae4" name="Hammer" {
        component "physics.Body2D" { type=dynamic allowSleep=false }
        component "physics.BoxCollider2D" { size=[1,1] }
        component "engine.SpriteRenderer" { sprite=asset("ffa3fc281bb24ec2f24d86aadd9202b0") }
        component "animation.AnimationPlayer" { clip=asset("a0a10000000000000000000000000005") playOnStart=true }
        component "engine.Script" { script "scriptreload.demo.Impact" {} }
    }
}`)
	return dir
}

type impactFrame struct {
	Hash           [32]byte
	Events, Shared int64
	Tasks, Timers  int
}

func impactState(t *testing.T, pc *play.Controller) impactFrame {
	t.Helper()
	w := pc.World()
	s := pc.Scene()
	r, ok := engine.ServiceOf[*runtime.Runtime](w, runtime.ServiceID)
	if !ok || len(r.Faults()) != 0 {
		t.Fatal("missing or faulted VM", r)
	}
	iid, ok := r.InstanceOf(s.Find(s.Root(), "Hammer"), "scriptreload.demo.Impact")
	if !ok {
		t.Fatal("missing hammer")
	}
	field := func(name string) vm.Value {
		v, ok := r.Field(iid, name)
		if !ok {
			t.Fatal(name)
		}
		return v
	}
	if field("shared") != field("alias") || field("shared") == (vm.Value{}) {
		t.Fatal("lost alias")
	}
	sim, ok := engine.ServiceOf[*systems.Sim](w, systems.ServiceID)
	if !ok || len(sim.Touches()) != 1 || sim.Touches()[0].Fresh {
		t.Fatal("expected an ongoing contact at tick", w.Time.Tick())
	}
	return impactFrame{pc.StateHash(), field("sequence").Int(), field("observed").Int(), r.Machine().Stats().Coroutines, tween.Of(w).Timers()}
}

type impactRecord struct {
	Tape, VM []byte
	Suspend  int
	Next     []impactFrame
}

func runImpact(t *testing.T, dir string, fps int, fresh bool) {
	t.Helper()
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc := s.App.Play()
	tick := func() { pc.Tick(1 / float64(fps)) }
	path := filepath.Join(dir, "impact.json")
	var rec impactRecord
	if !fresh {
		if err := pc.StartProject(); err != nil {
			t.Fatal(err)
		}
		for range fps / 4 {
			tick()
		}
		pc.Pause()
		if rec.Tape, err = pc.SaveTape(); err != nil {
			t.Fatal(err, pc.Timeline())
		}
		r, _ := engine.ServiceOf[*runtime.Runtime](pc.World(), runtime.ServiceID)
		if _, err = r.SnapshotBytes(); err == nil || !strings.Contains(err.Error(), "external await") {
			t.Fatal("timer requires a journal replay", err)
		}
		pc.Pause()
		for i := range fps + 1 {
			if i > 0 {
				tick()
			}
			state := impactState(t, pc)
			rec.Next = append(rec.Next, state)
			if state.Events == 12 && rec.VM == nil {
				if state.Shared != 7 || state.Tasks != 1 || state.Timers != 0 {
					t.Fatal("timer did not resume its waiter", state)
				}
				rec.Suspend = i
				if rec.VM, err = r.SnapshotBytes(); err != nil {
					t.Fatal(err)
				}
			}
		}
		if rec.Suspend == 0 {
			t.Fatal("missing suspension after timer")
		}
		if rec.Suspend+2 >= len(rec.Next) || rec.Next[rec.Suspend+1].Events != 12 || rec.Next[rec.Suspend+2].Events != 123 {
			t.Fatal("incorrect two-frame delay", rec.Suspend)
		}
		first, last := rec.Next[0], rec.Next[fps]
		if first.Events != 1 || first.Timers != 1 || first.Tasks != 1 || first.Shared != 0 || last.Events != 1234 || last.Shared != 12 || last.Timers != 0 || last.Tasks != 0 {
			t.Fatal("unexpected timeline", first, last)
		}
		pc.Stop()
		raw, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rec); err != nil || len(rec.Next) != fps+1 {
		t.Fatal("invalid recording", err)
	}
	if err := pc.OpenTape(rec.Tape); err != nil {
		t.Fatal(err)
	}
	// The timer, contacts and clip come from the Play journal. The VM can be restored directly once the external wait ends.
	pc.Pause()
	for i, want := range rec.Next {
		if i > 0 {
			tick()
		}
		if got := impactState(t, pc); got != want {
			t.Fatal("continuation", i, got, want)
		}
		if i == rec.Suspend {
			r, _ := engine.ServiceOf[*runtime.Runtime](pc.World(), runtime.ServiceID)
			s := pc.Scene()
			ref, ok := r.ResolveField(s.Find(s.Root(), "Hammer"), "scriptreload.demo.Impact", "observed")
			if !ok || !r.StoreField(&ref, vm.Int(-1)) || impactState(t, pc).Shared != -1 {
				t.Fatal("could not disturb the live value before restoring")
			}
			commit, err := r.PrepareRestore(rec.VM)
			if err != nil {
				t.Fatal(err)
			}
			commit()
			if got := impactState(t, pc); got != want {
				t.Fatal("restored VM", i, got, want)
			}
		}
	}
	t.Log("aliases shared both writes, 7 then 12")
	t.Log("timer resumed the waiter once")
	t.Log("contact stayed active without a second entry")
	t.Log("marker fired once after the coroutine")
	t.Log("coroutine resumed from the restored VM after two frames")
	t.Logf("impact replayed at %d fps, %d frames, events=1234, shared=12", fps, len(rec.Next))
}

func TestImpactReplay(t *testing.T) {
	if dir, fps := readReplayRequest(t); dir != "" {
		runImpact(t, dir, fps, true)
		return
	}
	for _, fps := range []int{30, 60, 144} {
		t.Run(strconv.Itoa(fps), func(t *testing.T) {
			dir := impactProject(t)
			if !t.Run("same-process", func(t *testing.T) { runImpact(t, dir, fps, false) }) {
				return
			}
			t.Run("fresh-process", func(t *testing.T) { runReplayChild(t, dir, fps, "impact replayed") })
		})
	}
}
