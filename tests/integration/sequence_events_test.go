package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
)

func TestSequenceAnimationScript(t *testing.T) {
	for _, test := range []struct {
		policy string
		speed  int
		at     float32
		tick   int
		skip   bool
	}{
		{"gameplay", 1, .5, 30, false}, {"all", 2, .5, 15, false}, {"all", 2, .75, 23, false}, {"presentation", 1, .5, 0, false}, {"gameplay", 1, .5, 0, true},
	} {
		t.Run(fmt.Sprintf("%s-%dx-%g-skip%v", test.policy, test.speed, test.at, test.skip), func(t *testing.T) {
			isolatedReadingProfile(t)
			root := copyExample(t, "last-signal")
			write := func(name, src string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0644); err != nil {
					t.Fatal(err)
				}
			}
			const script = "scripts/radio/receiver.aes"
			b, err := os.ReadFile(filepath.Join(root, script))
			if err != nil {
				t.Fatal(err)
			}
			write(script, strings.Replace(string(b), "script Receiver {", `script Receiver {
 var strikes int
 func OnAnimEvent(id int, payload float){
 if payload==3.5 { strikes++ }
 }
`, 1))
			write("assets/listen.aeanim", fmt.Sprintf(`anim version=1 length=2 {
 event t=%g name="Hit" payload=3.5 {}
 }`, test.at))
			write("assets/airlock.aesequence", fmt.Sprintf(`sequence version=1 {
 duration=70560000 fps=60
 role id="pilot" {kind="actor"}
 track id="attack" {kind="animClip" role="pilot" property="body"
 clip id="punch" {start=0 end=70560000 asset=asset("15d10000000000000000000000000005") speed=%d events="%s"}}
 }`, test.speed, test.policy))
			app := openAt(t, root)
			step := func() {
				t.Helper()
				if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
					t.Fatal("step", app.Engine.Err(), app.Scripts.Faults())
				}
			}
			step()
			sc := app.Scene
			owner := sc.Find(sc.Root(), "Camera")
			actor := sc.Find(sc.Root(), "Receiver")
			inst, ok := app.Scripts.InstanceOf(actor, "signal.radio.Receiver")
			if !ok {
				t.Fatal("missing script")
			}
			id, err := ids.ParseAssetID("15e10000000000000000000000000001")
			if err != nil {
				t.Fatal(err)
			}
			s := narrative.Of(app.Engine.MainWorld())
			run, err := s.PlaySequence(owner, id, "testing", "one", []narrative.Binding{{Role: "pilot", Target: actor}})
			if err != nil {
				t.Fatal(err)
			}
			if test.skip && !s.ControlSequence(owner, run, 0, "skip", "") {
				t.Fatal("skip")
			}
			hitAt := 0
			for tick := 1; tick <= 67; tick++ {
				step()
				n, ok := app.Scripts.Field(inst, "strikes")
				if !ok || n.Int() > 1 {
					t.Fatal("duplicate or missing field", tick, n.Int())
				}
				if n.Int() == 1 && hitAt == 0 {
					hitAt = tick
				}
			}
			if st, ok := s.SequenceState(owner, run); !ok || st.Phase != sequence.Completed {
				t.Fatal("playback", st, ok)
			}
			if hitAt != test.tick {
				t.Fatal("event tick", hitAt, "expected", test.tick)
			}
		})
	}
}
