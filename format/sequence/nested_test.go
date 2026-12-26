package sequence

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
)

func nestedRig(t *testing.T) (*Program, bank, ids.AssetID) {
	t.Helper()
	child, err := Parse([]byte(`sequence version=1 {
 duration=9 fps=24
 role id="Guest" { kind="actor" }
 track id="Hand" {kind="pose" role="Guest" property="x"
 clip id="hit" {start=0 end=9 key {at=0 value=0} key {at=8 value=8}}}
 marker id="enter" {at=0 kind="signal" target="start"}
 marker id="go" {at=2 kind="choice" target="gate" choices=["yes","no"]}
 marker id="reward" {at=4 kind="add" target="coins" branch="yes" group="coins" scope="attempt" value=2}
 marker id="wait" {at=5 kind="request" target="load"}
 marker id="end" {at=9 kind="signal" target="end"}
 }`), "child")
	if err != nil {
		t.Fatal(err)
	}
	id := ids.AssetID{Lo: 4}
	root, err := Parse([]byte(`sequence version=1 {
 duration=20 fps=30
 role id="Mira" {kind="actor"}
 role id="Channel" {kind="sequence"}
 track id="Entry" {kind="nested" role="Channel" property="insert"
 clip id="Intro" {start=3 end=15 speed=3 den=2 loop=9 fadeIn=4 asset=asset("`+id.String()+`") roles=[{child="Guest" parent="Mira"}]}}
 }`), "outer")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(root.Binary(), "outer")
	if err != nil || p.Revision() != root.Program().Revision() {
		t.Fatal(err)
	}
	return p, bank{id: child.Binary()}, id
}

func TestLinkedPlayback(t *testing.T) {
	p, src, child := nestedRig(t)
	id := ids.AssetID{Lo: 1}
	db := fresh()
	identity := Identity{"base", "work", "a", "1"}
	if _, err := p.New(identity, 1, db); err == nil {
		t.Fatal("unresolved playback")
	}
	linked, err := p.Link(id, src)
	if err != nil {
		t.Fatal(err)
	}
	if linked.Revision() == p.Revision() || !bytes.Equal(linked.Binary(), p.Binary()) {
		t.Fatal("identity")
	}
	dst := make([]Sample, 0, 2)
	for at := media.Tick(0); at <= 20; at++ {
		dst = linked.Evaluate(dst, at)
		if at < 3 || at >= 15 {
			if len(dst) != 0 {
				t.Fatal(at, dst)
			}
			continue
		}
		target := (at - 3) * 3 / 2 % 9
		if len(dst) != 1 || dst[0].Role != "Mira" || dst[0].Source != target || dst[0].Value != float32(target) || dst[0].Weight != min(1, float32(at-3)/4) {
			t.Fatal(at, target, dst)
		}
	}
	if testing.AllocsPerRun(100, func() { dst = linked.Evaluate(dst, 6) }) != 0 {
		t.Fatal("allocated")
	}
	r, err := linked.New(identity, 1, db)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Advance(20)
	if err != nil || len(out.Signals) != 1 || out.Signals[0].At != 3 || r.Snapshot().Cursor != 5 {
		t.Fatal(out, r.Snapshot(), err)
	}
	for i := range 2 {
		b, ok := r.Pending()
		if !ok || b.Kind != "choice" || r.Choose(b.Ticket, "yes") != nil {
			t.Fatal(b)
		}
		if _, err := r.Skip(); err != nil {
			t.Fatal(err)
		}
		ticket, ok := r.Pending()
		if !ok || ticket.Kind != "request" || r.Snapshot().Cursor != 7+media.Tick(6*i) {
			t.Fatal(ticket, r.Snapshot())
		}
		r, err = linked.Restore(r.Snapshot(), uint64(2+i), db)
		if err != nil {
			t.Fatal(err)
		}
		current, _ := r.Pending()
		if r.Confirm(ticket.Ticket, true) != ErrStale || current.Ticket.Key != ticket.Ticket.Key || r.Confirm(current.Ticket, true) != nil {
			t.Fatal("ticket")
		}
		if _, err := r.Advance(0); err != nil {
			t.Fatal(err)
		}
	}
	if r.Snapshot().Phase != Completed || db.values["coins"].Int != 9 || r.Snapshot().Branch != "" || r.Snapshot().Answers[0] != 1 || r.Snapshot().Answers[1] != 1 || len(db.applied) != 1 {
		t.Fatal(r.Snapshot(), db)
	}
	changed, err := Decode(src[child], "child")
	if err != nil {
		t.Fatal(err)
	}
	other := changed.score
	other.Markers = slices.Clone(other.Markers)
	other.Markers[2].Value = a.Int(30)
	updated, err := Compile(other)
	if err != nil {
		t.Fatal(err)
	}
	src[child] = updated.Binary()
	next, err := p.Link(id, src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = next.Restore(r.Snapshot(), 4, db); err != ErrState {
		t.Fatal("stale child accepted")
	}
}

func TestLinkedLimitsAndEdges(t *testing.T) {
	p, src, child := nestedRig(t)
	q, err := Decode(src[child], "child")
	if err != nil {
		t.Fatal(err)
	}
	s := q.score
	s.Markers = []Marker{s.Markers[0], s.Markers[len(s.Markers)-1]}
	q, err = Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	src[child] = q.Binary()
	id := ids.AssetID{Lo: 1}
	linked, err := p.Link(id, src)
	if err != nil {
		t.Fatal(err)
	}
	events := linked.events()
	if len(events) != 4 || events[1].At != 9 || events[1].Target != "end" || events[2].Target != "start" || events[3].At != 15 {
		t.Fatal(events)
	}
	for _, change := range []func(*Score){
		func(s *Score) { s.Tracks[0].Clips[0].Bindings[0].Child = "typo" },
		func(s *Score) { s.Tracks[0].Clips[0].Bindings = nil },
		func(s *Score) { s.Tracks[0].Clips[0].Bindings[0].Parent = "Channel" },
		func(s *Score) { s.Tracks[0].Clips[0].Window.Loop = 0 },
		func(s *Score) { s.Tracks[0].Clips[0].Window.Loop = 1 },
		func(s *Score) { s.Tracks[0].Clips[0].Window.Speed.Num = 500000 },
		func(s *Score) {
			s.Tracks = append(s.Tracks, Track{ID: "body", Kind: "pose", Role: "Mira", Property: "x", Clips: []Clip{{ID: "turn", Window: Window{Start: 3, End: 4, Speed: media.Rate{Num: 1, Den: 1}}, Keys: []Key{{At: 0}}}}})
		},
	} {
		next, err := Decode(p.Binary(), "outer")
		if err != nil {
			t.Fatal(err)
		}
		change(&next.score)
		if _, err = next.Link(id, src); err == nil {
			t.Fatal("bad link")
		}
	}
}

func TestNestedSignalsCrossSeveralLoopsPerTick(t *testing.T) {
	id := ids.AssetID{Lo: 25}
	child, err := Parse([]byte(`sequence version=1 {duration=1 fps=24
 marker id="a" {at=0 kind="signal" target="open"}
 marker id="b" {at=1 kind="signal" target="close"}
 }`), "short")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		num, den uint32
		want     []string
	}{
		{3, 1, []string{"open", "close", "open", "close", "open", "close"}},
		{5, 2, []string{"open", "close", "open", "close", "open"}},
		{1, 2, []string{"open"}},
	} {
		p, err := Compile(Score{Duration: 1, Rate: media.Rate{Num: 24, Den: 1}, Iterations: 1, Roles: []Role{{ID: "inner", Kind: "sequence"}}, Tracks: []Track{{ID: "sub", Kind: "nested", Role: "inner", Property: "x", Clips: []Clip{{ID: "loop", Asset: id, Window: Window{End: 1, Loop: 1, Speed: media.Rate{Num: test.num, Den: test.den}}}}}}})
		if err != nil {
			t.Fatal(err)
		}
		p, err = p.Link(ids.AssetID{Lo: 11}, bank{id: child.Binary()})
		if err != nil {
			t.Fatal(err)
		}
		run, err := p.New(Identity{"ship", "quest", "world", "session"}, 1, fresh())
		if err != nil {
			t.Fatal(err)
		}
		out, err := run.Advance(1)
		if err != nil || !out.Finished {
			t.Fatal(err, out)
		}
		var got []string
		for _, signal := range out.Signals {
			got = append(got, signal.Target)
		}
		if !slices.Equal(got, test.want) {
			t.Fatal(test, got)
		}
	}
}

func TestChildMarkerCrossesParentOnRetiming(t *testing.T) {
	p, src, id := nestedRig(t)
	root := p.score
	root.Markers = []Marker{{ID: "parent", At: 8, Kind: "signal", Target: "beacon"}}
	build := func(at media.Tick) *Program {
		t.Helper()
		child, err := Decode(src[id], "child")
		if err != nil {
			t.Fatal(err)
		}
		score := child.score
		score.Markers[3].At = at
		changed, err := Compile(score)
		if err != nil {
			t.Fatal(err)
		}
		before, err := Compile(root)
		if err != nil {
			t.Fatal(err)
		}
		link, err := before.Link(ids.AssetID{Lo: 11}, bank{id: changed.Binary()})
		if err != nil {
			t.Fatal(err)
		}
		return link
	}
	db := fresh()
	original := build(5)
	r, err := original.New(Identity{"base", "work", "a", "1"}, 1, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Skip(); err != nil {
		t.Fatal(err)
	}
	question, _ := r.Pending()
	if err = r.Choose(question.Ticket, "yes"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Skip(); err != nil {
		t.Fatal(err)
	}
	st, b := r.Snapshot(), r.Bookmark()
	if b.Marker != "Intro/0/wait" || st.Cursor != 7 {
		t.Fatal(st, b)
	}
	if _, err = build(8).RebaseSaved(st, b); err != ErrState {
		t.Fatal("child request crossed its parent signal", err)
	}
	same := build(6)
	state, err := same.RebaseSaved(st, b)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := same.Restore(state, 2, db)
	if err != nil {
		t.Fatal(err)
	}
	waiting, ok := loaded.Pending()
	if !ok || waiting.ID != b.Marker || loaded.Snapshot().Answers[0] != 1 {
		t.Fatal(waiting)
	}
}
