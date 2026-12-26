package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset/pipeline"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
)

type radioWatch struct{ emit func([]pipeline.Change) }

func (w *radioWatch) Start(_ string, _ []string, _ time.Duration, fn func([]pipeline.Change)) (func(), error) {
	w.emit = fn
	return func() {}, nil
}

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
	checkLive := func() {
		t.Helper()
		before, _ := run(original).Field("revision")
		active, _ := run(capture("live")).Field("revision")
		if active.Str == "" || active.Str != before.Str {
			t.Fatal("active line rebound during import", active, before)
		}
	}
	func() {
		pl := s.app.Pipeline
		watch := new(radioWatch)
		pl.SetWatcher(watch)
		jobs := make(chan func(), 4)
		applied, failed := 0, 0
		stop, err := pl.WatchOnMain(time.Millisecond, func(job func()) { jobs <- job }, func(b *pipeline.Batch) {
			for id := range b.Failed {
				failed++
				s.app.Loader.RejectSource(id)
			}
			if len(b.Imported) > 0 {
				if err := s.app.Loader.Swap(b.Imported, pl.Artifacts()); err != nil {
					t.Fatal(err)
				}
				applied++
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		notify := func(src string) func() {
			t.Helper()
			write(path, src)
			watch.emit([]pipeline.Change{{Path: "assets/radio.aedialogue"}})
			select {
			case fn := <-jobs:
				return fn
			case <-time.After(5 * time.Second):
				t.Fatal("missing worker result")
				return nil
			}
		}
		previous, ok := s.app.Loader.Dialogue(graph)
		if !ok {
			t.Fatal("missing prepared graph")
		}
		notify("invalid dialogue")()
		s.step()
		current, ok := s.app.Loader.Dialogue(graph)
		if !ok || !bytes.Equal(previous, current) || failed != 1 || pl.VerifyCurrent(graph) == nil {
			t.Fatal("failed import replaced working graph or became eligible for export")
		}
		checkLive()
		lateError := notify("still invalid")
		late := notify(strings.Replace(intro, "radio.hail", "radio.old", 1))
		notify(revised)()
		s.step()
		newest, ok := s.app.Loader.Dialogue(graph)
		if !ok || bytes.Equal(previous, newest) || pl.VerifyCurrent(graph) != nil {
			t.Fatal("valid edit did not publish")
		}
		late()
		lateError()
		data, ok := s.app.Loader.Dialogue(graph)
		if !ok || !bytes.Equal(newest, data) || applied != 1 || failed != 1 {
			t.Fatalf("stale callbacks replaced new revision: %d applied, %d rejected", applied, failed)
		}
		checkLive()
	}()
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
