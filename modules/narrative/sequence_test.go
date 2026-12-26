package narrative

import (
	"errors"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type movieFixture struct {
	asset.Resolver
	movie []byte
}

func (m movieFixture) Sequence(ids.AssetID) ([]byte, bool) { return m.movie, true }

type scriptFacts struct {
	aetext.Node
	paid   int
	reject bool
}

func (f *scriptFacts) Global(k string) (aetext.Value, bool) { return f.Field(k) }
func (f *scriptFacts) ApplyFacts(p []aetext.Field) error {
	if f.reject {
		return errors.New("inventory full")
	}
	for _, v := range p {
		if v.Name == "coins" {
			f.paid++
		}
		f.SetField(v.Name, v.Value)
	}
	return nil
}

type movieRefs struct{ *scene.Scene }

func (m movieRefs) RefValue(h scene.NodeHandle) (aetext.Value, bool) {
	return aetext.NodeRef(m.ID(h).String()), m.IsAlive(h)
}
func (m movieRefs) ResolveRef(v aetext.Value) (scene.NodeHandle, bool) {
	id, e := ids.ParseNodeID(v.Str)
	h := m.Handle(id)
	return h, e == nil && m.IsAlive(h)
}

func movieService(t *testing.T) (*Service, scene.NodeHandle, *scriptFacts) {
	t.Helper()
	b, err := os.ReadFile("../../examples/last-signal/assets/airlock.aesequence")
	if err != nil {
		t.Fatal(err)
	}
	src := strings.NewReplacer(`kind="shot"}`, `kind="shot" optional=true}`, `kind="screen"}`, `kind="screen" optional=true}`, `kind="bus"}`, `kind="bus" optional=true}`).Replace(string(b))
	return fixtureFromSource(t, src)
}

func fixtureFromSource(t *testing.T, src string) (*Service, scene.NodeHandle, *scriptFacts) {
	t.Helper()
	doc, err := sequence.Parse([]byte(src), "movie")
	if err != nil {
		t.Fatal(err)
	}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), movieFixture{movie: doc.Binary()}, scene.Options{})
	owner := sc.CreateWithID(sc.Root(), "presenter", ids.NodeID{Lo: 8})
	sc.Flush()
	w := engine.NewWorld("ship")
	f := &scriptFacts{}
	f.SetField("coins", aetext.Int(10))
	f.SetField("rewardCount", aetext.Int(0))
	w.SetService(persistence.ServiceID, f)
	s := &Service{sc: sc, world: w, module: New()}
	w.SetService(ServiceID, s)
	return s, owner, f
}
func saveMovie(t *testing.T, s *Service) *aetext.Node {
	t.Helper()
	sec := sequenceSection{}
	n := &aetext.Node{Head: "sequences"}
	if err := sec.Save(s.world, save.NewWriter(n, movieRefs{s.sc})); err != nil {
		t.Fatal(err)
	}
	if err := sec.CheckResources(s.world, n, nil); err != nil {
		t.Fatal(err)
	}
	return n
}
func loadMovie(s *Service, n *aetext.Node) error {
	return (sequenceSection{}).Load(s.world, save.NewReader(n, movieRefs{s.sc}))
}
func movieDigest(s *Service) [32]byte { h := rewind.NewHasher(); s.Hash(h); return h.Sum() }

func TestSequenceSaveRetryRewind(t *testing.T) {
	s, owner, f := movieService(t)
	movie := ids.AssetID{Lo: 4}
	if _, err := s.PlaySequence(owner, movie, "gate", "first", nil); err == nil {
		t.Fatal("accepted missing role")
	}
	start := func() int64 {
		id, err := s.PlaySequence(owner, movie, "gate", "first", []Binding{{Role: "Handle", Target: owner}, {Role: "Operator", Target: owner}})
		if err != nil {
			t.Fatal(err)
		}
		s.stepSequences(1.0 / 60)
		return id
	}
	id := start()
	token := func() int64 { return s.showing(owner, id).token }
	control := func(op, v string) bool { return s.ControlSequence(owner, id, token(), op, v) }
	prev := token()
	if prev == 0 || s.ControlSequence(s.sc.Root(), id, prev, "choose", "seal") || control("choose", "wrong") {
		t.Fatal("bad choice")
	}
	saved := saveMovie(t, s)
	digest := movieDigest(s)
	key := s.Capture(nil)
	if !control("choose", "seal") || movieDigest(s) == digest {
		t.Fatal("branch missing from hash")
	}
	s.Restore(key)
	if movieDigest(s) != digest || token() != prev {
		t.Fatal("rewind changed prompt")
	}
	for _, mutate := range []func(*aetext.Node){
		func(b *aetext.Node) { b.SetField("revision", aetext.String(strings.Repeat("e", 64))) },
		func(b *aetext.Node) { b.SetField("tries", aetext.Int(1<<32)) },
		func(b *aetext.Node) { b.SetField("slot", aetext.Int(1<<32)) },
		func(b *aetext.Node) { b.Blocks[0].SetField("target", aetext.NodeRef(ids.NodeID{Lo: 666}.String())) },
	} {
		bad := saved.Clone()
		mutate(bad.Blocks[0])
		if loadMovie(s, bad) == nil || movieDigest(s) != digest {
			t.Fatal("bad state replaced the live prompt")
		}
	}
	if err := loadMovie(s, saved); err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	if token() <= prev || s.ControlSequence(owner, id, prev, "choose", "seal") || !control("choose", "open") || control("choose", "open") {
		t.Fatal("stale or duplicate answer")
	}
	s.stepSequences(0.666666666)
	if len(s.SequenceFrame(owner, id, nil)) != 2 {
		t.Fatal("active actor clips missing")
	}
	snap := saveMovie(t, s)
	frac := s.showing(owner, id).fraction
	if frac == 0 {
		t.Fatal("test needs a fractional tick")
	}
	if err := loadMovie(s, snap); err != nil || s.showing(owner, id).fraction != frac {
		t.Fatal("lost time", err)
	}
	for press := range 2 {
		if !control("skip", "") {
			t.Fatal("skip did not coalesce", press)
		}
	}
	s.stepSequences(1.0 / 60)
	beforeProfile := movieDigest(s)
	stats := s.Profile()
	if len(stats.Sequences) != 1 || stats.Sequences[0].Progress.Target != "yard" || !stats.Sequences[0].Progress.Applied || stats.Sequences[0].Branch != "open" || movieDigest(s) != beforeProfile {
		t.Fatalf("profile changed progress or missed barrier and committed reward: %+v", stats)
	}
	pending, ok := s.showing(owner, id).run.Pending()
	if !ok || pending.Target != "yard" || f.paid != 1 {
		t.Fatal("skip lost barrier or reward", pending, f.paid)
	}
	old := token()
	if !control("fail", "") {
		t.Fatal("reject")
	}
	s.stepSequences(1.0 / 60)
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	if s.ControlSequence(owner, id, old, "accept", "") || !control("retry", "") {
		t.Fatal("invalid retry handling")
	}
	s.stepSequences(1.0 / 60)
	retry, _ := s.showing(owner, id).run.Pending()
	if retry.Ticket.Try != 2 || retry.Ticket.Key != pending.Ticket.Key || !control("accept", "") || control("accept", "") {
		t.Fatal("wrong ticket", retry)
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	st, _ := s.SequenceState(owner, id)
	if st.Phase != sequence.Completed || len(s.SequenceFrame(owner, id, nil)) != 0 {
		t.Fatal("not released", st)
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	id = start()
	if !control("choose", "open") || !control("skip", "") {
		t.Fatal("second run")
	}
	s.stepSequences(1.0 / 60)
	coins, _ := f.Global("coins")
	if coins.Int != 15 || f.paid != 1 {
		t.Fatal("reward issued twice")
	}
}
func TestSequenceSuspendedCommit(t *testing.T) {
	s, owner, f := movieService(t)
	id, err := s.PlaySequence(owner, ids.AssetID{Lo: 4}, "gate", "first", []Binding{{Role: "Handle", Target: owner}, {Role: "Operator", Target: owner}})
	if err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	x := s.showing(owner, id)
	if !s.ControlSequence(owner, id, x.token, "choose", "open") || !s.ControlSequence(owner, id, 0, "skip", "") {
		t.Fatal("choice")
	}
	f.reject = true
	s.stepSequences(1.0 / 60)
	if x.fault == "" || x.token == 0 {
		t.Fatal("ignored failure")
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	f.reject = false
	s.stepSequences(1.0 / 60)
	if _, ok := f.Global("unlocked"); ok || x.fault == "" || !s.ControlSequence(owner, id, x.token, "retry", "") {
		t.Fatal("unconfirmed retry")
	}
	s.stepSequences(1.0 / 60)
	if f.paid != 1 {
		t.Fatal("failed to resume")
	}
}

func TestSequencePrepareOwnership(t *testing.T) {
	s, owner, _ := movieService(t)
	id, err := s.createSequence(owner, ids.AssetID{Lo: 4}, "gate", "session", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if s.startPrepared(owner, id) == nil || s.bindSequence(owner, id, "foreign", owner) || s.bindSequence(s.sc.Root(), id, "Handle", owner) {
		t.Fatal("invalid preparation")
	}
	s.stepSequences(1.0 / 60)
	if s.showing(owner, id).token != 0 || len(s.SequenceFrame(owner, id, nil)) != 0 {
		t.Fatal("advanced before play")
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	k := s.Capture(nil)
	if !s.bindSequence(owner, id, "Operator", owner) || !s.bindSequence(owner, id, "Handle", owner) {
		t.Fatal("bind")
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	if err := s.startPrepared(owner, id); err != nil {
		t.Fatal(err)
	}
	if s.bindSequence(owner, id, "Handle", s.sc.Root()) || !s.ControlSequence(owner, id, 0, "pause", "") {
		t.Fatal("active owner")
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	if s.showing(owner, id).token != 0 || !s.ControlSequence(owner, id, 0, "resume", "") {
		t.Fatal("pause")
	}
	s.stepSequences(1.0 / 60)
	if s.showing(owner, id).token == 0 {
		t.Fatal("no choice")
	}
	s.Restore(k)
	if s.startPrepared(owner, id) == nil {
		t.Fatal("binding leaked into rewind")
	}
}

type nestedMovieFixture struct {
	asset.Resolver
	programs map[ids.AssetID][]byte
}

func (f nestedMovieFixture) Sequence(id ids.AssetID) ([]byte, bool) {
	b, ok := f.programs[id]
	return b, ok
}

func TestSequenceNestedBindingUnload(t *testing.T) {
	s, _, _ := movieService(t)
	a := ids.AssetID{Lo: 21}
	b := ids.AssetID{Lo: 22}
	src := nestedMovieFixture{programs: map[ids.AssetID][]byte{}}
	parse := func(text string) []byte {
		t.Helper()
		d, err := sequence.Parse([]byte(text), "nested")
		if err != nil {
			t.Fatal(err)
		}
		return d.Binary()
	}
	src.programs[a] = parse(`sequence version=1 {
 duration=70560000 fps=30 role id="Door" {kind="actor"} role id="Slot" {kind="sequence"}
 track id="Movie" {kind="nested" property="cut" role="Slot"
 clip id="Play" {start=0 end=70560000 asset=asset("` + b.String() + `") roles=[{child="Actor" parent="Door"}]}}
 marker id="Question" {at=0 kind="choice" target="ask" choices=["open","hold"]}
 }`)
	child := `sequence version=1 {
 duration=70560000 fps=30 role id="Actor" {kind="actor"}
 track id="Look" {kind="pose" role="Actor" property="angle" clip id="Pose" {start=0 end=70560000 key {at=0 value=42}}}
 marker id="Speech" {at=0 kind="choice" target="line" choices=["yes","no"]}
 marker id="Load" {at=0 order=1 kind="request" target="room" branch="yes"}
 }`
	src.programs[b] = parse(child)
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), src, scene.Options{})
	s.sc = sc
	owners := []scene.NodeHandle{sc.CreateWithID(sc.Root(), "first", ids.NodeID{Lo: 1}), sc.CreateWithID(sc.Root(), "second", ids.NodeID{Lo: 2})}
	region := sc.CreateWithID(sc.Root(), "region", ids.NodeID{Lo: 3})
	actor := sc.CreateWithID(region, "guest", ids.NodeID{Lo: 4})
	sc.Flush()
	var runs [2]int64
	for i, h := range owners {
		target := h
		if i == 0 {
			target = actor
		}
		id, err := s.PlaySequence(h, a, "work", "first", []Binding{{Role: "Door", Target: target}})
		if err != nil {
			t.Fatal(err)
		}
		runs[i] = id
	}
	for _, answer := range []string{"open", "yes"} {
		s.stepSequences(1.0 / 60)
		for i, h := range owners {
			x := s.showing(h, runs[i])
			if !s.ControlSequence(h, runs[i], x.token, "choose", answer) {
				t.Fatal("invalid answer", answer)
			}
		}
	}
	s.stepSequences(1.0 / 60)
	save := saveMovie(t, s)
	token := s.showing(owners[0], runs[0]).token
	src.programs[b] = parse(strings.Replace(child, "value=42", "value=99", 1))
	if loadMovie(s, save) == nil {
		t.Fatal("changed child accepted")
	}
	swapped := strings.Replace(child, `choices=["yes","no"]`, `choices=["no","yes"]`, 1)
	src.programs[b] = parse(swapped)
	saved, err := aetext.Parse(aetext.Write(save), "nested.save")
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range saved.Blocks {
		answer := block.Blocks[0]
		option, _ := answer.Field("option")
		if answer.Head != "answer" || answer.Label != "Play/Speech" || option.Str != "yes" {
			t.Fatal(answer)
		}
	}
	if err := loadMovie(s, saved); err != nil {
		t.Fatal(err)
	}
	for i, h := range owners {
		st, _ := s.SequenceState(h, runs[i])
		if st.Answers[0] != 2 || st.Phase != sequence.Waiting {
			t.Fatal("reordered choice", st)
		}
	}
	roundtrip := saveMovie(t, s)
	corrupt := roundtrip.Clone()
	corrupt.Blocks[0].Blocks[0].SetField("option", aetext.String("no"))
	if loadMovie(s, corrupt) == nil {
		t.Fatal("silently rerouted choice")
	}
	src.programs[b] = parse(child)
	if err := loadMovie(s, roundtrip); err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	for i, h := range owners {
		frame := s.SequenceFrame(h, runs[i], nil)
		if len(frame) != 1 || frame[0].Role != "Door" || frame[0].Value != 42 || frame[0].Track != "Play/Look" {
			t.Fatal(frame)
		}
		st, _ := s.SequenceState(h, runs[i])
		if st.Branch != "open" || st.Answers[0] != 1 || st.Phase != sequence.Waiting {
			t.Fatal(st)
		}
	}
	if s.ControlSequence(owners[0], runs[0], token, "accept", "") {
		t.Fatal("stale delivery")
	}
	sc.Destroy(region)
	sc.Flush()
	s.stepSequences(1.0 / 60)
	cancelled, _ := s.SequenceState(owners[0], runs[0])
	if cancelled.Phase != sequence.Cancelled || len(s.SequenceFrame(owners[0], runs[0], nil)) != 0 {
		t.Fatal("stuck on unload")
	}
	x := s.showing(owners[1], runs[1])
	if !s.ControlSequence(owners[1], runs[1], x.token, "accept", "") {
		t.Fatal("sibling lost its request")
	}
}

func TestSequenceRetimedSave(t *testing.T) {
	const original = `sequence version=1 {
 duration=352800000 fps=60
 marker id="decision" {at=0 kind="choice" target="ask" choices=["open","seal"]}
 marker id="pay" {at=70560000 kind="add" value=5 group="reward" scope="attempt" target="coins" branch="open"}
 marker id="count" {at=70560000 order=1 kind="add" value=1 group="reward" scope="attempt" target="rewardCount" branch="open"}
 marker id="enter" {at=211680000 kind="request" target="yard" branch="open"}
 }`
	s, owner, f := fixtureFromSource(t, original)
	id, err := s.PlaySequence(owner, ids.AssetID{Lo: 1}, "gate", "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.stepSequences(1.0 / 60)
	if !s.ControlSequence(owner, id, s.showing(owner, id).token, "choose", "open") {
		t.Fatal("choice")
	}
	s.stepSequences(1.25)
	paid := saveMovie(t, s)
	s.stepSequences(2)
	before := s.showing(owner, id)
	prompt, ok := before.run.Pending()
	if !ok || prompt.ID != "enter" || f.paid != 1 {
		t.Fatal(prompt, f.paid)
	}
	prev := before.token
	waiting := saveMovie(t, s)
	source := string(aetext.Write(waiting))
	legacy := waiting.Clone()
	legacy.Blocks[0].RemoveField("marker")
	legacy.Blocks[0].RemoveField("address")
	legacy.Blocks[0].SetField("next", aetext.Int(int64(before.run.Snapshot().Next)))
	if err := (sequenceSection{}).Migrate(legacy, 1, 2); err != nil {
		t.Fatal(err)
	}
	same, _, _ := fixtureFromSource(t, original)
	if err := loadMovie(same, legacy); err != nil {
		t.Fatal(err)
	}
	if err := (sequenceSection{}).Migrate(legacy, 3, 2); err == nil {
		t.Fatal("future save")
	}
	revised := strings.NewReplacer("70560000", "141120000", "211680000", "282240000", `["open","seal"]`, `["seal","open"]`).Replace(original)
	for _, bad := range []string{strings.Replace(revised, "value=5", "value=50", 1), strings.Replace(revised, "enter", "other", 1), strings.Replace(revised, "yard", "docks", 1), strings.Replace(revised, "seal", "closed", 1)} {
		broken, _, _ := fixtureFromSource(t, bad)
		digest := movieDigest(broken)
		if err := loadMovie(broken, waiting); err == nil || movieDigest(broken) != digest {
			t.Fatal("incompatible edit replaced director", bad)
		}
	}
	for _, slot := range []*aetext.Node{paid, waiting} {
		next, h, db := fixtureFromSource(t, revised)
		if loadMovie(next, legacy) == nil {
			t.Fatal("old indices used after revision change")
		}
		db.Node = *f.Node.Clone()
		doc, err := aetext.Parse(aetext.Write(slot), "previous.save")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Blocks[0].RemoveField("next") || doc.Blocks[0].RemoveField("answers") {
			t.Fatal("ordinal persisted")
		}
		if err := (sequenceSection{}).CheckResources(next.world, doc, nil); err != nil {
			t.Fatal(err)
		}
		if err := loadMovie(next, doc); err != nil {
			t.Fatal(err)
		}
		x := next.showing(h, id)
		st := x.run.Snapshot()
		if st.Branch != "open" || st.Revision == before.score.Revision() || st.Identity != before.run.Snapshot().Identity {
			t.Fatal(st)
		}
		if slot == paid {
			if st.Cursor != 141120000 || st.Phase != sequence.Playing {
				t.Fatal(st)
			}
			next.stepSequences(2)
		} else {
			next.stepSequences(1.0 / 60)
		}
		after, ok := x.run.Pending()
		if !ok || after.ID != prompt.ID || after.Ticket.Key != prompt.Ticket.Key || x.run.Snapshot().Cursor != 282240000 || x.token <= prev && slot == waiting {
			t.Fatal(after, x.run.Snapshot())
		}
		if !next.ControlSequence(h, id, x.token, "accept", "") {
			t.Fatal("resolve")
		}
		next.stepSequences(1)
		coins, _ := db.Global("coins")
		count, _ := db.Global("rewardCount")
		if x.run.Snapshot().Phase != sequence.Completed || db.paid != 0 || coins.Int != 15 || count.Int != 1 {
			t.Fatal(x.run.Snapshot(), db)
		}
		if err := loadMovie(next, saveMovie(t, next)); err != nil {
			t.Fatal(err)
		}
	}
	if string(aetext.Write(waiting)) != source {
		t.Fatal("modified old save")
	}
}
