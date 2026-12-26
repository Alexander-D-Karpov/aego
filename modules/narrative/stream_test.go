package narrative

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type radioFixture struct {
	asset.Resolver
	bytes []byte
}

func (f radioFixture) Dialogue(ids.AssetID) ([]byte, bool) { return f.bytes, true }

type radioLevel struct{ id ids.NodeID }

func (l *radioLevel) LevelOwner(scene.NodeHandle) ids.NodeID { return l.id }

func TestRestoreStreamedSpeaker(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
  entry id="call" {name="start" next={id="incoming" to="report"}}
  line id="report" {text="radio.hail" next={id="confirm" to="done"}}
  end id="done" {result="sent"}
 }`), "drone")
	if err != nil {
		t.Fatal(err)
	}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), radioFixture{bytes: d.Binary()}, scene.Options{})
	ownerID, levelID := ids.NodeID{Lo: 3}, ids.NodeID{Lo: 4}
	owner := sc.CreateWithID(sc.Root(), "drone", ownerID)
	sc.Flush()
	world := engine.NewWorld("radio")
	levels := &radioLevel{}
	s := &Service{sc: sc, world: world, module: New()}
	world.SetService(ServiceID, s)
	world.SetService("tiles.levels", levels)
	id := ids.AssetID{Lo: 1}
	if _, err := s.Start(owner, id, "start", 0); err != nil {
		t.Fatal(err)
	}
	sec := saveSection{}
	snapshot := func() *aetext.Node {
		t.Helper()
		n := &aetext.Node{Head: "narrative"}
		if err := sec.Save(world, save.NewWriter(n, movieRefs{sc})); err != nil {
			t.Fatal(err)
		}
		return n
	}
	load := func(n *aetext.Node) error { return sec.Load(world, save.NewReader(n, movieRefs{sc})) }
	local := snapshot()
	levels.id = levelID
	streamed := snapshot()
	sc.Destroy(owner)
	sc.Flush()
	if load(local) == nil {
		t.Fatal("missing ordinary speaker accepted")
	}
	if err := load(streamed); err != nil {
		t.Fatal(err)
	}
	s.publish()
	if _, ok := s.Observe(id, 0); ok || s.sessions[0].lineTicks != 0 {
		t.Fatal("advanced a dormant conversation")
	}
	pending := snapshot()
	if err := load(pending); err != nil {
		t.Fatal(err)
	}
	before := s.Capture(nil)
	for range persistence.MaxLevelDepth + 2 {
		s.publish()
	}
	if s.sessions[0].run != nil {
		t.Fatal("orphaned conversation survived activation deadline")
	}
	s.Restore(before)
	level := sc.CreateWithID(sc.Root(), "relay", levelID)
	sc.CreateWithID(level, "drone", ownerID)
	sc.Flush()
	levels.id = ids.NodeID{Lo: 5}
	s.publish()
	if s.sessions[0].run != nil {
		t.Fatal("attached a conversation to a replacement from a different level")
	}
	levels.id = levelID
	s.Restore(before)
	s.publish()
	if o, ok := s.Observe(id, 0); !ok || o.OwnerID != ownerID || o.State.Phase != dialogue.Line {
		t.Fatal(o, ok)
	}
}
