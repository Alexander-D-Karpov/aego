package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"aego/contracts/persistence"
	"aego/format/aetext"
	"aego/modules/narrative"
	"aego/modules/savegame"
	"aego/save"
)

func TestDialogueChangedGraphAndLegacySlot(t *testing.T) {
	root := copyExample(t, "ui-coop")
	path := filepath.Join(root, "assets", "radio.aedialogue")
	const intro = `dialogue version=1 {
 screen=asset("14000000000000000000000000000002")
 entry "Arrival" id="entry" { name="start" next={id="go" to="greeting"} }
 line "Mira" id="greeting" { text="radio.hail" next={id="done" to="bye"} }
 end id="bye" { result="ok" }
}`
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(path, intro)
	write(path+".meta", `meta version=1 {
 id="15000000000000000000000000000001"
 importer="dialogue"
 importerVersion=1
 settings {}
}`)
	s := openStationAt(t, root, 60)
	store := save.NewStore(t.TempDir())
	s.app.Engine.SetService(persistence.StoreID, store)
	service := savegame.Of(s.world)
	capture := func(slot string) *save.Doc {
		t.Helper()
		d, e := service.Capture(slot)
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	legacy := capture("legacy")
	legacy.Sections = slices.DeleteFunc(legacy.Sections, func(sec save.Section) bool { return sec.ID == narrative.ID || sec.ID == narrative.ID+".sequences" })
	if err := store.Write("legacy", save.Encode(legacy), nil); err != nil {
		t.Fatal(err)
	}
	graph, ok := s.app.Pipeline.Lookup("assets/radio.aedialogue")
	if !ok {
		t.Fatal("missing graph")
	}
	if _, err := narrative.Of(s.world).Start(s.root, graph, "start", 0); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		s.step()
	}
	if err := service.ApplyFacts([]aetext.Field{{Name: "radio.count", Value: aetext.Int(17)}}); err != nil {
		t.Fatal(err)
	}
	original := capture("before")
	data := save.Encode(original)
	if err := store.Write("before", data, nil); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		got, err := store.Read("before")
		if err != nil || !bytes.Equal(data, got) {
			t.Fatal("reading changed the source save", err)
		}
	}
	reimport := func(src string) {
		t.Helper()
		write(path, src)
		b, e := s.app.Pipeline.Reimport(graph)
		if e != nil || len(b.Failed) != 0 || len(b.Imported) == 0 {
			t.Fatalf("reimport %+v %v", b, e)
		}
		if e = s.app.Loader.Swap(b.Imported, s.app.Pipeline.Artifacts()); e != nil {
			t.Fatal(e)
		}
	}
	run := func(doc *save.Doc) *aetext.Node {
		t.Helper()
		sec, ok := doc.Section(narrative.ID)
		if !ok || len(sec.Node.Blocks) != 1 {
			t.Fatal("missing active line")
		}
		b := sec.Node.Blocks[0]
		if id, _ := b.Field("point"); id.Str != "greeting" {
			t.Fatal(id)
		}
		return b
	}
	load := func() error {
		t.Helper()
		doc, err := store.Load("before")
		if err != nil {
			t.Fatal(err)
		}
		return service.Apply(doc)
	}
	const revised = `dialogue version=1 {
 screen=asset("14000000000000000000000000000002")
 end id="bye" { result="ok" }
 line "Operator" id="greeting" { text="radio.reply" next={id="done" to="bye"} }
 entry "In" id="entry" { name="begin" next={id="go" to="greeting"} }
}`
	reimport(revised)
	if err := load(); err != nil {
		t.Fatal(err)
	}
	current := run(capture("after"))
	old := run(original)
	v, _ := current.Field("revision")
	if prev, _ := old.Field("revision"); v.Str == prev.Str {
		t.Fatal("expected the reimported graph")
	}
	for _, k := range []string{"logic", "lineTicks", "phase", "step", "run", "point", "entry"} {
		a, _ := old.Field(k)
		b, _ := current.Field(k)
		if a.Kind != b.Kind || a.Str != b.Str || a.Int != b.Int {
			t.Fatal(k, a, b)
		}
	}
	unchanged()
	if err := service.ApplyFacts([]aetext.Field{{Name: "radio.count", Value: aetext.Int(18)}}); err != nil {
		t.Fatal(err)
	}
	reimport(strings.ReplaceAll(revised, "greeting", "other"))
	if err := load(); err == nil || !strings.Contains(err.Error(), "migrate") {
		t.Fatal("missing compatibility error", err)
	}
	if err := service.Load("before"); err != nil {
		t.Fatal(err)
	}
	service.Flush()
	for range 5 {
		s.step()
	}
	if s.app.Scene != s.scene {
		t.Fatal("incompatible graph replaced the scene")
	}
	if v, _ := service.Global("radio.count"); v.Int != 18 {
		t.Fatal("compatibility check replaced live facts", v)
	}
	run(capture("failed"))
	unchanged()
	if err := service.Load("legacy"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if !s.app.Engine.Step(s.app.Driver()) || len(s.app.Scripts.Faults()) != 0 {
			t.Fatal("load", s.app.Scripts.Faults())
		}
	}
	if s.app.Scene == s.scene {
		t.Fatal("legacy scene was not loaded")
	}
	service = savegame.Of(s.app.Engine.MainWorld())
	if _, ok := service.Global("radio.count"); ok {
		t.Fatal("stale story facts")
	}
	restored := capture("restored")
	for _, id := range []string{narrative.ID, narrative.ID + ".sequences"} {
		sec, ok := restored.Section(id)
		if !ok || len(sec.Node.Blocks) != 0 {
			t.Fatal(id, "kept an active run")
		}
	}
	unchanged()
}
