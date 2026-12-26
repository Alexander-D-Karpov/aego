package narrative

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/animation/anim"
	"go.akarpov.ru/aego/scene"
)

type filmResolver struct {
	asset.Resolver
	clip *anim.Clip
}

func (r filmResolver) Anim(ids.AssetID) ([]byte, bool) { return anim.Marshal(r.clip), true }
func (r filmResolver) Decoded(_ ids.AssetID, _ string, build func() (any, error)) (any, error) {
	return build()
}

func TestFilmScrubClipsBeforeExplicitChannels(t *testing.T) {
	id := ids.AssetID{Lo: 77}
	c := &anim.Clip{Length: 2, Loop: anim.LoopRepeat, Events: []anim.Event{{T: 1, Name: "Hit"}}, Tracks: []anim.Track{
		{Property: anim.SpriteProp, Kind: schema.KindAssetRef, Keys: []anim.Key{{V: anim.Asset(id)}, {T: 1, V: anim.Asset(ids.AssetID{Lo: 88})}}},
		{Property: anim.RootProp, Kind: schema.KindVec2, Keys: []anim.Key{{V: anim.Lanes([4]float32{2, 5})}}},
		{Property: "transform.position", Target: "Hand", Kind: schema.KindVec2, Keys: []anim.Key{{V: anim.Lanes([4]float32{2, 3})}}},
	}}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), filmResolver{clip: c}, scene.Options{})
	actor := sc.Create(sc.Root(), "hero")
	hand := sc.Create(actor, "Hand")
	sc.Flush()
	sc.SetPresentationLocal(actor, scene.Transform2D{Position: mathx.V2(6, 9)})
	base := sc.Revision()
	resolve := func(string) scene.NodeHandle { return actor }
	var f FilmFrame
	samples := []sequence.Sample{
		{Kind: "pose", Property: "x", Value: 11, Weight: 1},
		{Kind: "property", Property: "engine.SpriteRenderer.tint.a", Value: 0, Weight: .25},
		{Kind: "animClip", Asset: id, Weight: .5},
	}
	for _, test := range []struct {
		second int64
		lo     uint64
	}{{0, 77}, {1, 88}, {5, 88}, {2, 77}, {1, 88}} {
		samples[2].Source = media.Tick(test.second) * media.Second
		f.Clear()
		f.Compose(sc, samples, resolve)
		if sp, ok := f.Sprite(actor); !ok || sp.Frame.Lo != test.lo || sp.Alpha.Apply(1) != .75 {
			t.Fatal(test, sp)
		}
		if p, ok := f.Pose(actor); !ok || p.Position != mathx.V2(11, 7) {
			t.Fatal("composition", p, ok)
		}
		if p, ok := f.Pose(hand); !ok || p.Position != mathx.V2(1, 1.5) {
			t.Fatal("child track", p, ok)
		}
	}
	if sc.Revision() != base || sc.Local(actor).Position.X != 0 {
		t.Fatal("scrub touched simulation")
	}
}

func TestFilmOwnersRestoreLivePresentation(t *testing.T) {
	s, a, _ := movieService(t)
	b := s.sc.Create(s.sc.Root(), "other")
	c := s.sc.Create(s.sc.Root(), "third")
	h := s.sc.Create(s.sc.Root(), "motor")
	s.sc.Flush()
	base := scene.IdentityTransform()
	base.Rotation = .2
	s.sc.SetPresentationLocal(h, base)
	start := func(owner scene.NodeHandle, name string, dt float64) int64 {
		t.Helper()
		run, err := s.PlaySequence(owner, ids.AssetID{Lo: 41}, "gate", name, []Binding{{"Handle", h}, {"Operator", owner}})
		if err != nil {
			t.Fatal(err)
		}
		s.stepSequences(0)
		if !s.ControlSequence(owner, run, s.showing(owner, run).token, "choose", "open") {
			t.Fatal("choice")
		}
		s.stepSequences(dt)
		if !s.ControlSequence(owner, run, 0, "pause", "") {
			t.Fatal("pause")
		}
		return run
	}
	check := func(angle float32) {
		t.Helper()
		before := movieDigest(s)
		s.drawSequences()
		m := s.sc.RenderWorld(h)
		if math.Abs(math.Atan2(float64(m[1]), float64(m[0]))-float64(angle)) > 1e-5 || s.sc.World(h)[1] != 0 || movieDigest(s) != before {
			t.Fatal(angle, m, s.sc.World(h))
		}
	}
	id := start(a, "one", 1.25)
	check(mathx.Pi / 4)
	second := start(b, "two", 1)
	check(mathx.Pi / 6)
	key := s.Capture(nil)
	if !s.ControlSequence(a, id, 0, "cancel", "") {
		t.Fatal("old cancel")
	}
	s.stepSequences(0)
	check(mathx.Pi / 6)
	third := start(c, "three", .5)
	check(0)
	base.Rotation = -.7
	s.sc.SetPresentationLocal(h, base)
	if !s.ControlSequence(c, third, 0, "cancel", "") {
		t.Fatal("latest cancel")
	}
	s.stepSequences(0)
	check(mathx.Pi / 6)
	s.Restore(key)
	if s.sc.RenderWorld(h)[1] >= 0 {
		t.Fatal("stale presentation on rewind")
	}
	check(mathx.Pi / 6)
	if !s.ControlSequence(b, second, 0, "cancel", "") {
		t.Fatal("new cancel")
	}
	s.stepSequences(0)
	check(mathx.Pi / 4)
	s.sc.Destroy(a)
	s.sc.Flush()
	s.stepSequences(0)
	check(base.Rotation)
}

func TestSequenceIndependentScenes(t *testing.T) {
	const source = `sequence version=1 {
 duration=141120000 fps=60
 role id="Pilot" {kind="actor"}
 role id="Wing" {kind="actor" optional=true}
 track id="Travel" {kind="pose" role="Pilot" property="x"
   clip id="Step" {start=0 end=141120000 key {at=0 value=0} key {at=70560000 value=10}}}
 track id="Radio" {kind="pose" role="Wing" property="x"
   clip id="Blink" {start=0 end=141120000 key {at=0 value=30}}}
 }`
	a, left, _ := fixtureFromSource(t, source)
	b, right, _ := fixtureFromSource(t, source)
	assetID := ids.AssetID{Lo: 41}
	build := func(s *Service, first bool) (scene.NodeHandle, scene.NodeHandle) {
		x := s.sc.CreateWithID(s.sc.Root(), "Mira", ids.NodeID{Lo: 12})
		y := s.sc.CreateWithID(s.sc.Root(), "Anton", ids.NodeID{Lo: 13})
		s.sc.Flush()
		if first {
			return x, y
		}
		return y, x
	}
	p, q := build(a, true)
	u, v := build(b, false)
	start := func(s *Service, h, pilot, wing scene.NodeHandle) int64 {
		t.Helper()
		before := movieDigest(s)
		if id, err := s.PlaySequence(h, assetID, "mission", "run", []Binding{{"Wing", wing}}); err == nil || id != 0 || movieDigest(s) != before {
			t.Fatal("claimed missing required role")
		}
		id, err := s.PlaySequence(h, assetID, "mission", "run", []Binding{{"Pilot", pilot}, {"Wing", wing}})
		if err != nil || id != 1 {
			t.Fatal(id, err)
		}
		return id
	}
	one := start(a, left, p, q)
	two := start(b, right, u, v)
	check := func(s *Service, h scene.NodeHandle, want float32) {
		t.Helper()
		s.drawSequences()
		if x := s.sc.RenderWorld(h).Apply(mathx.Vec2{}).X; x != want || s.sc.WorldPosition(h).X != 0 {
			t.Fatal(s.sc.ID(h), x, want)
		}
	}
	a.stepSequences(0.5)
	b.stepSequences(1)
	check(a, p, 5)
	check(a, q, 30)
	check(b, u, 10)
	check(b, v, 30)
	sibling := movieDigest(b)
	a.sc.Destroy(q)
	a.sc.Flush()
	a.stepSequences(0)
	if len(a.SequenceFrame(left, one, nil)) != 1 {
		t.Fatal("optional role lost the surviving lane")
	}
	if err := loadMovie(a, saveMovie(t, a)); err != nil {
		t.Fatal(err)
	}
	check(a, p, 5)
	a.sc.Destroy(p)
	a.sc.Flush()
	a.stepSequences(0)
	if st, _ := a.SequenceState(left, one); st.Phase != sequence.Cancelled || movieDigest(b) != sibling {
		t.Fatal(st)
	}
	check(b, u, 10)
	check(b, v, 30)
	b.stepSequences(1)
	if st, _ := b.SequenceState(right, two); st.Phase != sequence.Completed {
		t.Fatal(st)
	}
	check(b, u, 0)
	check(b, v, 0)
}
