package sequence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
)

type store struct {
	values  map[string]a.Value
	applied [][]a.Field
	fail    string
}

func (s *store) Global(key string) (a.Value, bool) { v, ok := s.values[key]; return v, ok }
func (s *store) ApplyFacts(group []a.Field) error {
	for _, f := range group {
		if f.Name == s.fail {
			return fmt.Errorf("refused %s", f.Name)
		}
	}
	for _, f := range group {
		s.values[f.Name] = f.Value
	}
	s.applied = append(s.applied, slices.Clone(group))
	return nil
}
func fresh() *store {
	return &store{values: map[string]a.Value{"coins": a.Int(7), "rewardCount": a.Int(0), "status": a.String("Ready"), "gateOpen": a.Bool(false)}}
}
func airlock(t *testing.T) *Program {
	t.Helper()
	data, err := os.ReadFile("../../examples/last-signal/assets/airlock.aesequence")
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(data, "airlock")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(d.Binary(), "prepared")
	if err != nil {
		t.Fatal(err)
	}
	if p.revision != d.Program().Revision() || !bytes.Equal(p.Binary(), d.Binary()) {
		t.Fatal("unstable revision")
	}
	d2, err := Parse(d.Text(), "saved")
	if err != nil || d2.Program().Revision() != p.revision {
		t.Fatal("round trip", err)
	}
	return p
}
func begin(t *testing.T, p *Program, db *store, iteration int, attempt int, answer string) *Run {
	t.Helper()
	id := Identity{"station", "twoRelays", fmt.Sprint(attempt), fmt.Sprint(iteration)}
	r, err := p.New(id, 1, db)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := r.Skip(); err != nil || out.Finished || len(out.Signals) != 0 || r.state.Phase != Choosing {
		t.Fatal("skip passed choice", err)
	}
	b, ok := r.Pending()
	if !ok || len(b.Choices) != 2 || b.ID != "question" {
		t.Fatal(b)
	}
	b.Choices[0] = "wrong"
	if r.Choose(b.Ticket, "wrong") != ErrAnswer {
		t.Fatal("mutable answers")
	}
	if err = r.Choose(b.Ticket, answer); err != nil {
		t.Fatal(err)
	}
	if r.Choose(b.Ticket, answer) != ErrStale {
		t.Fatal("accepted duplicate choice")
	}
	return r
}

const sec = media.Second

type outcome struct {
	At                           media.Tick
	Frame                        int
	Branch, Status               string
	Coins, Rewards               int64
	GateOpen, InYard             bool
	Commits, Transitions, Finals int
}

func execute(t *testing.T, p *Program, answer string, at media.Tick, frame int, skip bool) outcome {
	t.Helper()
	db := fresh()
	r := begin(t, p, db, 1, 1, answer)
	transitions, finals, signals := 0, 0, 0
	moves := func(delta media.Tick, fast bool) {
		t.Helper()
		var v Result
		var err error
		if fast {
			v, err = r.Skip()
		} else {
			v, err = r.Advance(delta)
		}
		if err != nil || fast && len(v.Signals) > 0 {
			t.Fatalf("%s %d %v %v", answer, at, v, err)
		}
		if v.Finished {
			finals++
		}
		signals += len(v.Signals)
	}
	moveTo := func(target media.Tick) {
		t.Helper()
		moves(target-r.state.Cursor, false)
		if r.state.Phase == Waiting {
			if r.state.Cursor != 7*sec {
				t.Fatal("wrong barrier", r.state)
			}
		}
	}
	moveTo(at)
	for range 3 {
		if b, ok := r.Pending(); ok {
			if b.Target != "yard" || b.Kind != "request" || db.values["coins"].Int != 12 || db.values["rewardCount"].Int != 1 {
				t.Fatal(at, b, db.values)
			}
			if skip {
				moves(0, true)
				moves(0, true)
			}
			old := b
			saved := r.Snapshot()
			next, err := p.Restore(saved, 2, db)
			if err != nil {
				t.Fatal(err)
			}
			r = next
			b, ok = r.Pending()
			if !ok || b.Ticket.Key != old.Ticket.Key || r.Confirm(old.Ticket, true) != ErrStale {
				t.Fatal("restore lost barrier identity")
			}
			if err = r.Confirm(b.Ticket, true); err != nil || r.Confirm(b.Ticket, true) != ErrStale {
				t.Fatal("duplicate acknowledgement", err)
			}
			transitions++
			if r.state.Cursor < at {
				moveTo(at)
			}
		}
		moves(8*sec, skip)
	}
	if r.state.Phase != Completed || finals != 1 || r.state.Cursor != 8*sec {
		t.Fatal(at, r.state, finals)
	}
	ended, err := p.Restore(r.Snapshot(), 3, db)
	if err != nil {
		t.Fatal(err)
	}
	r = ended
	moves(0, true)
	moves(sec, false)
	got := outcome{at, frame, answer, db.values["status"].Str, db.values["coins"].Int, db.values["rewardCount"].Int, db.values["gateOpen"].Bool, db.values["inYard"].Bool, len(db.applied), transitions, finals}
	want := outcome{at, frame, "open", "Completed", 12, 1, true, true, 3, 1, 1}
	if answer == "seal" {
		want = outcome{at, frame, "seal", "Sealed", 7, 0, false, false, 1, 0, 1}
	}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if answer == "open" {
		if !skip && signals != 3 {
			t.Fatal("missing start or final signal")
		}
		if g := db.applied[0]; len(g) != 3 || g[0].Name != "unlocked" || g[1].Name != "gateOpen" {
			t.Fatal("order", g)
		}
		if g := db.applied[1]; len(g) != 4 || g[0].Name != "coins" || g[1].Name != "rewardCount" || g[2].Name != "status" || !strings.HasPrefix(g[3].Name, receiptPrefix) {
			t.Fatal("non-atomic payment", g)
		}
	} else if signals != 0 {
		t.Fatal("wrong branch")
	}
	return got
}
func TestAirlockSkipMatrix(t *testing.T) {
	p := airlock(t)
	var report []outcome
	positions := map[media.Tick]int{}
	add := func(at media.Tick) {
		for offset := media.Tick(-1); offset <= 1; offset++ {
			if point := at + offset; point >= 0 && point <= p.Duration() {
				positions[point] = -1
			}
		}
	}
	for _, m := range p.score.Markers {
		add(m.At)
	}
	for _, tr := range p.score.Tracks {
		for _, clip := range tr.Clips {
			add(clip.Window.Start)
			add(clip.Window.End)
		}
	}
	for i := range 481 {
		positions[sec*media.Tick(i)/60] = i
	}
	var points []media.Tick
	for pos := range positions {
		points = append(points, pos)
	}
	slices.Sort(points)
	if len(points) != 481+18 {
		t.Fatalf("got %d skip positions, want 481 fixed ticks and 18 adjacent boundaries", len(points))
	}
	for _, answer := range []string{"open", "seal"} {
		execute(t, p, answer, 0, 0, false)
		for _, at := range points {
			report = append(report, execute(t, p, answer, at, positions[at], true))
		}
	}
	if name := os.Getenv("AEGO_SEQUENCE_REPORT"); name != "" {
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d branches × %d positions including 481 fixed boundaries", 2, len(points))
}

func TestRejectedGroupCancellationAndRetry(t *testing.T) {
	p := airlock(t)
	db := fresh()
	r := begin(t, p, db, 1, 1, "open")
	if _, err := r.Advance(2*sec - 1); err != nil || !r.Cancel() || r.Cancel() || len(db.applied) != 0 {
		t.Fatal("premature commit")
	}
	r = begin(t, p, db, 2, 1, "open")
	if _, err := r.Advance(2 * sec); err != nil || !r.Cancel() || !db.values["gateOpen"].Bool || db.values["coins"].Int != 7 {
		t.Fatal("door state")
	}
	db.fail = "rewardCount"
	r = begin(t, p, db, 3, 1, "open")
	if _, err := r.Skip(); err == nil || r.state.Cursor != 6*sec || len(db.applied) != 1 || db.values["coins"].Int != 7 {
		t.Fatal("partial payment")
	}
	db.fail = ""
	db.values["coins"] = a.Int(math.MaxInt64)
	if _, err := r.Skip(); err == nil || len(db.applied) != 1 {
		t.Fatal("overflow")
	}
	db.values["coins"] = a.Int(7)
	if _, err := r.Skip(); err != nil || len(db.applied) != 2 {
		t.Fatal("retry", err)
	}
	b, _ := r.Pending()
	if err := r.Confirm(b.Ticket, false); err != nil {
		t.Fatal(err)
	}
	r, err := p.Restore(r.Snapshot(), 9, db)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := r.Pending()
	if old.Ticket.Key != b.Ticket.Key || r.Retry(b.Ticket) != ErrStale || r.Retry(old.Ticket) != nil {
		t.Fatal("failed barrier identity")
	}
	now, _ := r.Pending()
	if now.Ticket.Key != b.Ticket.Key || r.Confirm(old.Ticket, true) != ErrStale || r.Confirm(now.Ticket, true) != nil {
		t.Fatal("stale callback")
	}
	if out, err := r.Advance(0); err != nil || !out.Finished || len(db.applied) != 3 {
		t.Fatal("continuation", err)
	}
	for i := 4; i < 6; i++ {
		r = begin(t, p, db, i, i-3, "open")
		if _, err := r.Skip(); err != nil || db.values["coins"].Int != 12+5*int64(i-4) {
			t.Fatal("attempt scope", err)
		}
	}
}
