package narrative

import (
	"errors"
	"os"
	"strings"
	"testing"

	"aego/asset"
	"aego/contracts/persistence"
	"aego/core/ids"
	"aego/core/rewind"
	"aego/engine"
	"aego/format/aetext"
	"aego/format/sequence"
	"aego/save"
	"aego/scene"
	"aego/schema"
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
	src := strings.NewReplacer(`kind="shot"}`, `kind="shot" optional=true}`, `kind="screen"}`, `kind="screen" optional=true}`).Replace(string(b))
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
		id, err := s.PlaySequence(owner, movie, "gate", "first", []Binding{{Role: "Mira", Target: owner}})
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
	if !control("skip", "") || !control("skip", "") {
		t.Fatal("skip did not coalesce")
	}
	s.stepSequences(1.0 / 60)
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
	id, err := s.PlaySequence(owner, ids.AssetID{Lo: 4}, "gate", "first", []Binding{{Role: "Mira", Target: owner}})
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
	if s.startPrepared(owner, id) == nil || s.bindSequence(owner, id, "foreign", owner) || s.bindSequence(s.sc.Root(), id, "Mira", owner) {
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
	if !s.bindSequence(owner, id, "Mira", owner) {
		t.Fatal("bind")
	}
	if err := loadMovie(s, saveMovie(t, s)); err != nil {
		t.Fatal(err)
	}
	if err := s.startPrepared(owner, id); err != nil {
		t.Fatal(err)
	}
	if s.bindSequence(owner, id, "Mira", s.sc.Root()) || !s.ControlSequence(owner, id, 0, "pause", "") {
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
