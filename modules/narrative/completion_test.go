package narrative

import (
	"testing"

	"aego/contracts/scriptwait"
	"aego/core/ids"
	"aego/engine"
	"aego/format/dialogue"
	"aego/scene"
	"aego/schema"
)

type completionLog [][2]uint64

func (w *completionLog) Complete(typ, id uint64) { *w = append(*w, [2]uint64{typ, id}) }

func TestCompletionOnce(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
 variables=[{name="power" type="int" scope="session" default=9223372036854775807}]
 entry id="entry" {name="start" next={id="begin" to="question"}}
 choice id="question" {
  fallback={id="unavailable" to="off"}
  ticks=2 timeout={id="late" to="off"}
  option id="stay" {text="reply.stay" next={id="agree" to="ok"}}
  option id="charge" {text="reply.charge" next={id="overload" to="plus"}}
 }
 add id="plus" {var="power" value=1 next={id="charged" to="ok"}}
 end id="ok" {result="accepted"}
 end id="off" {result="offline"}
 }`), "panel")
	if err != nil {
		t.Fatal(err)
	}
	for _, exit := range []string{"choose", "cancel", "error", "timeout", "removed", "transfer", "replace"} {
		t.Run(exit, func(t *testing.T) {
			sc := scene.New(scene.NewTypes(schema.NewRegistry()), radioFixture{bytes: d.Binary()}, scene.Options{})
			h := sc.Create(sc.Root(), "sender")
			sc.Flush()
			sc.UpdateTransforms()
			w := engine.NewWorld("radio")
			svc := &Service{sc: sc, world: w, module: New()}
			var log completionLog
			w.SetService(scriptwait.ServiceID, &log)
			w.SetService(ServiceID, svc)
			run, err := svc.Start(h, ids.AssetID{Lo: 3}, "start", 0)
			if err != nil {
				t.Fatal(err)
			}
			x := &svc.sessions[0]
			key := uint64(x.token)
			x.completion = key
			p, _ := svc.Prompt(h, run)
			if !svc.awaiting(key) || len(p.Offers) != 2 {
				t.Fatal("no wait", p)
			}
			// The script system has dispatched the first offer.
			x.notify = false
			svc.publish()
			if x.run.Snapshot().Remaining != 1 || len(log) != 0 {
				t.Fatal("wrong deadline", x.run.Snapshot().Remaining, log)
			}
			if svc.Choose(h, run, p.Token+1, 0, "charge") || svc.Choose(h, run, p.Token, 1, "stay") || svc.Choose(h, run, p.Token, 0, "bogus") || len(log) != 0 {
				t.Fatal("invalid input consumed prompt")
			}
			switch exit {
			case "choose":
				if !svc.Choose(h, run, p.Token, 0, "stay") || svc.Choose(h, run, p.Token, 0, "charge") {
					t.Fatal("double submit")
				}
			case "cancel":
				if !svc.Cancel(h, run, p.Token) || svc.Cancel(h, run, p.Token) {
					t.Fatal("cancel")
				}
			case "error":
				if svc.Choose(h, run, p.Token, 0, "charge") || x.run.Phase() != dialogue.Failed {
					t.Fatal("overflow")
				}
			case "removed":
				sc.Destroy(h)
				sc.Flush()
			case "replace":
				saveSection{}.LoadAbsent(w)
			case "transfer":
				if !svc.Transfer(h, run, p.Token, 0, 1) || !svc.awaiting(key) || svc.Choose(h, run, p.Token, 1, "charge") {
					t.Fatal("stale seat")
				}
				moved, _ := svc.Prompt(h, run)
				if !svc.Choose(h, run, moved.Token, 1, "stay") {
					t.Fatal("new seat")
				}
			}
			for range 4 {
				svc.publish()
			}
			if len(log) != 1 || log[0] != [2]uint64{typeCompletion, key} || svc.awaiting(key) {
				t.Fatal("completion", log)
			}
			got, _ := svc.Prompt(h, run)
			if (exit == "choose" || exit == "transfer") && got.Result != "accepted" || exit == "timeout" && got.Result != "offline" || exit == "cancel" && got.Phase != "cancelled" {
				t.Fatalf("wrong ending %+v", got)
			}
		})
	}
}
