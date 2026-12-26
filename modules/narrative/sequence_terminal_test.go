package narrative

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
)

type filmMessages struct {
	names []string
	sent  []string
}

func (m *filmMessages) Intern(s string) vm.Value {
	m.names = append(m.names, s)
	return vm.Int(int64(len(m.names) - 1))
}
func (*filmMessages) Flush() {}
func (m *filmMessages) Emit(_ scene.NodeHandle, _ scriptevents.EventID, args []vm.Value) {
	m.sent = append(m.sent, m.names[args[2].Int()]+"/"+m.names[args[3].Int()])
}

func TestSequenceLastTick(t *testing.T) {
	const source = `sequence version=1 {
 duration=2352000 fps=60
 marker id="branch" {at=1176000 kind="choice" target="decision" choices=["yes","no"]}
 marker id="last" {at=2352000 kind="add" target="coins" value=5 group="reward" scope="attempt" branch="yes"}
 marker id="notify" {at=2352000 order=1 kind="signal" target="tail"}
}`
	for _, mode := range []string{"natural", "doubleSkip", "reload", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			s, h, f := fixtureFromSource(t, source)
			events := &filmMessages{}
			s.world.SetView(scriptevents.ServiceID, events)
			id, err := s.PlaySequence(h, ids.AssetID{Lo: 1}, "finish", "attempt", nil)
			if err != nil {
				t.Fatal(err)
			}
			tick := func() { s.stepSequences(1.0 / 60) }
			reload := func() {
				t.Helper()
				if err := loadMovie(s, saveMovie(t, s)); err != nil {
					t.Fatal(err)
				}
			}
			tick()
			token := s.showing(h, id).token
			control := func(action string) bool { return s.ControlSequence(h, id, token, action, "yes") }
			if token == 0 || control("skip") || !control("choose") || control("choose") {
				t.Fatal("answer ownership")
			}
			want := []string{"choice/decision"}
			if mode == "natural" {
				want = append(want, "signal/tail")
			} else {
				for press := range 2 {
					if !control("skip") {
						t.Fatal("skip must coalesce", press)
					}
				}
				if mode == "reload" {
					reload()
				}
				if mode == "cancel" && !control("cancel") {
					t.Fatal("owned cancel")
				}
			}
			finish := sequence.Completed
			paid := 1
			if mode == "cancel" {
				finish = sequence.Cancelled
				paid = 0
			}
			want = append(want, string(finish)+"/")
			tick()
			for range 3 {
				if control("cancel") || control("choose") || control("skip") || control("retry") || control("accept") {
					t.Fatal("acted after terminal state")
				}
				reload()
				tick()
				x := s.showing(h, id)
				progress := x.run.Progress()
				coins, _ := f.Global("coins")
				if x.run.Snapshot().Phase != finish || x.active() || x.token != 0 || f.paid != paid || coins.Int != int64(10+5*paid) || progress.Applied != (paid == 1) || !slices.Equal(events.sent, want) {
					t.Fatal(x.run.Snapshot(), progress, f.paid, coins, events.sent)
				}
			}
		})
	}
}

func TestSequenceExternalRequest(t *testing.T) {
	const source = `sequence version=1 {
 duration=2352000 fps=60
 marker id="reserve" {at=1176000 kind="add" target="coins" value=5 scope="attempt" group="reward"}
 marker id="connect" {at=1176000 order=1 kind="request" target="uplink"}
}`
	broken := strings.Replace(source, `kind="request"`, `kind="externalEffect"`, 1)
	if _, err := sequence.Parse([]byte(broken), "bad"); err == nil || !strings.Contains(err.Error(), "externalEffect") {
		t.Fatal("undeclared effect was not diagnosed", err)
	}
	for _, mode := range []string{"cancel", "fail", "unload"} {
		t.Run(mode, func(t *testing.T) {
			s, h, f := fixtureFromSource(t, source)
			events := &filmMessages{}
			s.world.SetView(scriptevents.ServiceID, events)
			id, err := s.PlaySequence(h, ids.AssetID{Lo: 1}, "link", "attempt", nil)
			if err != nil {
				t.Fatal(err)
			}
			tick := func() { s.stepSequences(1.0 / 60) }
			control := func(tok int64, op string) bool { return s.ControlSequence(h, id, tok, op, "") }
			token := func() int64 { return s.showing(h, id).token }
			if !control(0, "skip") {
				t.Fatal("skip")
			}
			tick()
			first := token()
			before, ok := s.showing(h, id).run.Pending()
			if !ok || first == 0 || before.Target != "uplink" || f.paid != 1 || control(0, "skip") {
				t.Fatal(before, first)
			}
			if mode != "fail" {
				if mode == "cancel" {
					if !control(0, "cancel") || control(first, "accept") {
						t.Fatal("late completion")
					}
				} else {
					s.sc.Destroy(h)
					s.sc.Flush()
				}
				tick()
				if control(first, "accept") || f.paid != 1 || s.showing(h, id) != nil && s.showing(h, id).active() {
					t.Fatal("unreleased operation")
				}
				return
			}
			if !control(first, "fail") || control(first, "accept") {
				t.Fatal("duplicate response")
			}
			tick()
			fail := token()
			if !control(fail, "retry") || control(fail, "retry") {
				t.Fatal("duplicate retry")
			}
			tick()
			after, ok := s.showing(h, id).run.Pending()
			now := token()
			if !ok || before.Ticket.Key != after.Ticket.Key || after.Ticket.Try != 2 || now <= fail || control(first, "accept") || !control(now, "accept") || control(now, "accept") {
				t.Fatal("stale resolution", before, after)
			}
			if err := loadMovie(s, saveMovie(t, s)); err != nil {
				t.Fatal(err)
			}
			tick()
			tick()
			if !slices.Equal(events.sent, []string{"request/uplink", "failed/uplink", "request/uplink", "completed/"}) || f.paid != 1 {
				t.Fatal(events.sent, f.paid)
			}
		})
	}
}
