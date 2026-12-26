package editor

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

func openTimeline(t *testing.T, src string) *timeline {
	t.Helper()
	dir := t.TempDir()
	docs := document.NewManager(document.Options{Root: dir})
	ed := &context.Editor{Docs: docs}
	ws := workspace.New(dir, nil)
	hooks := ext.New(ext.Deps{Editor: ed, Workspace: ws, Templates: templates.New()})
	if err := hooks.Run(narrative.ID, Hook); err != nil {
		t.Fatal(err)
	}
	req := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/scene.aesequence", Kind: asset.ArtSequence}
	if err := document.WriteAtomic(docs.Abs(req.Path), []byte(src)); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Handler != timelineHandler || doc.Source == nil || !ws.Has("asset.document/"+doc.Asset.String()) {
		t.Fatal("sequence tab missing")
	}
	v, ok := doc.View.(*timeline)
	if !ok {
		t.Fatal("missing timeline view")
	}
	v.refresh()
	if v.issue != nil {
		t.Fatal(v.issue)
	}
	return v
}

func TestSequenceVisibleClipsKeepSourceOrder(t *testing.T) {
	v := openTimeline(t, `sequence version=1 {
 duration=1000 fps=30
 role id="lead" {kind="actor"}
 track id="a" {kind="pose" role="lead" property="x"
 clip id="last" {start=300 end=430 key {at=0 value=5}}
 clip id="first" {start=30 end=200 key {at=0 value=5}}
 clip id="mid" {start=200 end=300 key {at=0 value=5}}}
 }`)
	v.offset, v.span = 200, 100
	if got := v.visibleClips(0); len(got) != 1 || got[0] != 2 {
		t.Fatal("window", got)
	}
	v.choose("last", false)
	v.drag = &clipGesture{kind: "move", delta: -95}
	if got := v.visibleClips(0); len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatal("drag into view", got)
	}
	v.drag = nil
	v.offset, v.span = 430, 100
	if got := v.visibleClips(0); len(got) != 0 {
		t.Fatal("gap", got)
	}
}

func TestSequenceDocumentGroupHistory(t *testing.T) {
	v := openTimeline(t, `sequence version=1 {
 duration=1000 fps=30
 role id="lead" {kind="actor"}
 track id="a" {kind="pose" role="lead" property="x"
 clip id="pan" {start=30 end=200 speed=2 den=3 key {at=0 value=5} key {at=100 value=35}}
 clip id="tail" {start=300 end=430 key {at=0 value=5}}}
 track id="b" {kind="pose" role="lead" property="y" clip id="drop" {start=50 end=210 key {at=0 value=0}}}
 }`)
	v.choose("pan", false)
	v.choose("drop", true)
	before := bytes.Clone(v.doc.Source.Code.Bytes())
	gesture := clipGesture{rev: v.rev, kind: "move", delta: 101}
	if err := v.editClips(gesture); err == nil || v.doc.Dirty() {
		t.Fatal("crossed neighbor")
	}
	gesture.delta = 13
	if err := v.editClips(gesture); err != nil {
		t.Fatal(err)
	}
	if err := v.editClips(gesture); err == nil {
		t.Fatal("late mouse release committed twice")
	}
	v.refresh()
	_, a := v.clip("pan")
	_, b := v.clip("drop")
	_, tail := v.clip("tail")
	if a.Window.Start != 43 || b.Window.Start != 63 || tail.Window.Start != 300 {
		t.Fatal(a, b, tail)
	}
	moved := bytes.Clone(v.doc.Source.Code.Bytes())
	if err := v.doc.Binding.Undo(); err != nil || !bytes.Equal(v.doc.Source.Code.Bytes(), before) || v.doc.Dirty() {
		t.Fatal("group undo", err)
	}
	if err := v.doc.Binding.Redo(); err != nil || !bytes.Equal(v.doc.Source.Code.Bytes(), moved) {
		t.Fatal("redo", err)
	}
	v.refresh()
	if err := v.modifyTrack(v.rev, "b", "locked"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	rev := v.rev
	if err := v.editClips(clipGesture{rev: rev, kind: "move", delta: -12}); err == nil || rev != v.doc.Source.Code.Rev() {
		t.Fatal("partial edit on locked group")
	}
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.copySelection()
	if err := v.paste(550); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.selected) != 2 || len(v.tracks[0].clips) != 3 || v.tracks[0].clips[2].Window.Start != 550 || v.tracks[1].clips[1].Window.Start != 570 {
		t.Fatal("clipboard timing")
	}
	v.choose("pan", false)
	if err := v.editClips(clipGesture{rev: v.rev, kind: "split", base: 101}); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	for pos := a.Window.Start; pos < a.Window.End; pos++ {
		w := v.tracks[0].clips[0].Window
		if pos >= 101 {
			w = v.tracks[0].clips[1].Window
		}
		want, _ := a.Window.Sample(pos)
		if got, err := w.Sample(pos); err != nil || got != want {
			t.Fatal(pos, got, want, err)
		}
	}
	if err := v.ed.Docs.SaveAsset(v.doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(v.ed.Docs.Abs(v.doc.Path))
	if err != nil || !bytes.Equal(data, v.doc.Source.Code.Bytes()) {
		t.Fatal("save", err)
	}
	v.clipDialog(false)
	stale := v.ed.TakeQuestions()[0]
	if err := v.ed.Docs.CloseAsset(v.doc.Asset, false); err != nil {
		t.Fatal(err)
	}
	stale.Submit(stale.Values)
	if v.editErr == nil {
		t.Fatal("closed tab accepted old dialog")
	}
	reopened, err := v.ed.Docs.OpenAsset(document.AssetRequest{Asset: v.doc.Asset, Path: v.doc.Path, Kind: asset.ArtSequence})
	if err != nil || !bytes.Equal(data, reopened.Source.Code.Bytes()) {
		t.Fatal("reopen", err)
	}
}

func TestSequenceTimelineScrubAndSnap(t *testing.T) {
	v := openTimeline(t, firstSequence)
	r := v.program.Rate()
	v.step(1)
	one, _ := r.At(1)
	if one != v.cursor {
		t.Fatal(v.cursor)
	}
	v.step(-1)
	if v.cursor != 0 {
		t.Fatal(v.cursor)
	}
	v.jump(true, true)
	if v.cursor != media.Second {
		t.Fatal("marker", v.cursor)
	}
	v.jump(true, false)
	if v.cursor != 2*media.Second {
		t.Fatal("end key", v.cursor)
	}
	v.jump(false, false)
	if v.cursor != 0 {
		t.Fatal("start key", v.cursor)
	}
	v.grid = 1
	if v.snap(123*media.Second/100, 1, false) != media.Second || v.snap(126*media.Second/100, 1, false) != media.Second*3/2 {
		t.Fatal("musical grid")
	}
	v.grid = 2
	if v.snap(1500, 1, false) != 1470 {
		t.Fatal("audio grid")
	}
	v.grid = 3
	if v.snap(1500, 3000, false) != 1500 {
		t.Fatal("no snap")
	}
	v.to, v.from, v.repeat = 2*media.Second, media.Second, true
	v.toggle(1)
	v.advance(5.5)
	if v.cursor != media.Second*3/2 || !v.playing {
		t.Fatal("loop", v.cursor)
	}
	v.zoom(.25, 4)
	if diff := v.offset + scaledTicks(v.span, .25) - v.program.Duration()/4; diff != 0 {
		t.Fatal("zoom drift", diff)
	}
	if v.doc.Dirty() || v.doc.CanUndo() {
		t.Fatal("scrubbing changed source")
	}
	v.choose("Approach", false)
	for _, tc := range []struct {
		kind  string
		delta media.Tick
	}{
		{"left", media.Second / 2}, {"slip", media.Second}, {"right", -media.Second / 2}, {"stretch", media.Second},
	} {
		if err := v.editClips(clipGesture{rev: v.rev, kind: tc.kind, delta: tc.delta}); err != nil {
			t.Fatal(tc, err)
		}
		v.refresh()
	}
	_, c := v.clip("Approach")
	if c.Window.In != 3*media.Second/2 || c.Window.Speed.Num != 1 || c.Window.Speed.Den != 2 {
		t.Fatal(c.Window)
	}
}

func TestSequenceFormsAndSolo(t *testing.T) {
	v := openTimeline(t, firstSequence)
	submit := func(args ...string) {
		t.Helper()
		q := v.ed.TakeQuestions()
		if len(q) != 1 || len(q[0].Fields) != len(args) {
			t.Fatalf("form %v", q)
		}
		q[0].Submit(args)
		if v.editErr != nil {
			t.Fatal(v.editErr)
		}
		v.refresh()
	}
	v.newTrack()
	submit("Truck", "pose", "Lead", "y")
	v.clipDialog(true)
	submit("move", "0", "141120000", "0", "3/2", "120", "60")
	v.seek(media.Second)
	v.keyDialog()
	submit("105840000", "12", "inQuad")
	samples := v.program.Evaluate(nil, v.cursor)
	if !slices.ContainsFunc(samples, func(s sequence.Sample) bool { return s.Clip == "move" && s.Value == 12 }) {
		t.Fatal(samples)
	}
	v.markerDialog("")
	submit("second", "70560000", "1", "request", "level", "", "", "", "", "", "")
	if len(v.markers) != 2 {
		t.Fatal("markers")
	}
	v.pickCue(0)
	submit("second")
	submit("second", "70560000", "1", "request", "bridge", "", "", "", "", "", "", "OK")
	if v.cursor != media.Second || stringValue(v.markers[1], "target") != "bridge" {
		t.Fatal("edit grouped marker")
	}
	v.pickCue(0)
	submit("second")
	submit("second", "70560000", "1", "request", "bridge", "", "", "", "", "", "", "Remove")
	if len(v.markers) != 1 || attr(v.markers[0]) != "Focus" {
		t.Fatal("wrong marker removed")
	}
	v.editRange()
	submit("70560000", "0", fmt.Sprint(v.program.Duration()), "100", "Once", "705600000", "24000/1001", "unscaled")
	if v.to != 10*media.Second || v.program.Rate().Den != 1001 || !v.program.Unscaled() {
		t.Fatal("rate", v.to, v.program.Rate())
	}
	if err := v.modifyTrack(v.rev, "Truck", "up"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if attr(v.tracks[0].node) != "Truck" {
		t.Fatal("reorder")
	}
	if err := v.modifyTrack(v.rev, "Truck", "muted"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if out := v.program.Evaluate(nil, media.Second); len(out) != 1 || out[0].Track != "Pan" {
		t.Fatal("mute", out)
	}
}

type shotCamera struct {
	Active bool    `aego:"active"`
	Zoom   float32 `aego:"zoom"`
}

func TestSequencePreviewIsolated(t *testing.T) {
	for _, saved := range []bool{false, true} {
		v := openTimeline(t, `sequence version=1 {
   duration=352800000 fps=30
   role id="Operator" {kind="actor"}
   role id="Bridge" {kind="shot"}
   track id="move" {kind="pose" role="Operator" property="x"
    clip id="walk" {start=70560000 end=141120000 key {at=0 value=-1} key {at=70560000 value=1}}}
   track id="spin" {kind="pose" role="Operator" property="angle" clip id="half" {start=70560000 end=141120000 key {at=0 value=180}}}
   track id="camera" {kind="shot" role="Bridge" property="zoom" clip id="cut" {start=70560000 end=141120000 key {at=0 value=100}}}
   marker id="loot" {at=70600000 kind="add" target="coins" value=100 group="bonus" scope="world"}
  }`)
		types := scene.NewTypes(schema.NewRegistry())
		if err := scene.RegisterComponent[shotCamera](types, schema.Name("engine.Camera2D")); err != nil {
			t.Fatal(err)
		}
		if err := sceneio.RegisterUnknown(types); err != nil {
			t.Fatal(err)
		}
		if err := types.Schema().Freeze(); err != nil {
			t.Fatal(err)
		}
		sc := scene.New(types, nil, scene.Options{})
		lead := sc.Create(sc.Root(), "Jo")
		cam := sc.Create(sc.Root(), "Bridge")
		*scene.Add[shotCamera](sc, cam) = shotCamera{Active: true, Zoom: 64}
		pose := sc.Local(lead)
		pose.Position.X = 7
		sc.SetLocal(lead, pose)
		sc.Flush()
		doc := v.ed.Docs.New("scenes/current.aescene", sc)
		if saved {
			if err := v.ed.Docs.Save(doc.ID); err != nil {
				t.Fatal(err)
			}
		}
		original := doc.PreviewBytes()
		before := sc.Revision()
		if err := v.preview.open(v); err == nil {
			t.Fatal("required target missing")
		}
		if err := v.bind(v.track("camera"), roleBinding{doc.ID, sc.ID(lead)}); err == nil {
			t.Fatal("actor used as camera")
		}
		if err := v.bind(v.track("move"), roleBinding{doc.ID, sc.ID(lead)}); err != nil {
			t.Fatal(err)
		}
		if err := v.preview.open(v); err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct {
			time    media.Tick
			x, zoom float32
		}{
			{media.Second, -1, 100}, {media.Second * 3 / 2, 0, 100}, {media.Second * 2, 7, 64}, {media.Second, -1, 100}, {0, 7, 64},
		} {
			v.seek(step.time)
			v.preview.update(v)
			other := v.ed.SequencePreview()
			if other == nil || other == sc {
				t.Fatal("missing preview", v.editErr)
			}
			if got := other.Local(other.Handle(sc.ID(lead))).Position.X; got != step.x {
				t.Fatal("x", got)
			}
			angle := float32(0)
			if step.time >= media.Second && step.time < 2*media.Second {
				angle = mathx.Pi
			}
			if got := other.Local(other.Handle(sc.ID(lead))).Rotation; got != angle {
				t.Fatal("angle", got, angle)
			}
			camera, ok := scene.Get[shotCamera](other, other.Handle(sc.ID(cam)))
			if !ok || camera.Zoom != step.zoom || !camera.Active {
				t.Fatal(camera)
			}
			if !bytes.Equal(original, doc.PreviewBytes()) || sc.Revision() != before || v.doc.Dirty() {
				t.Fatal("source changed while scrubbing")
			}
		}
		v.preview.tick()
		v.preview.tick()
		if v.ed.SequencePreview() != nil {
			t.Fatal("hidden preview retained")
		}
		if err := v.preview.open(v); err != nil {
			t.Fatal(err)
		}
		if err := v.ed.Docs.CloseAsset(v.doc.Asset, false); err != nil {
			t.Fatal(err)
		}
		if v.ed.SequencePreview() != nil || v.preview.scene != nil || !bytes.Equal(original, doc.PreviewBytes()) {
			t.Fatal("preview retained on close")
		}
	}
}

func TestSequenceCurvePreservesTicks(t *testing.T) {
	v := openTimeline(t, `sequence version=1 {
 duration=1000000000 fps=60
 role id="lead" {kind="actor"}
 track id="pan" {kind="pose" role="lead" property="x"
 clip id="panKeys" {start=0 end=300000000 key {at=70560001 value=0} key {at=141120001 value=1}}}
 }`)
	v.choose("panKeys", false)
	if err := v.openKeys(); err != nil {
		t.Fatal(err)
	}
	g := v.curve
	g.curve.Keys[0].Interp = curve.InterpBezier
	g.curve.Keys[0].Tangent = curve.TangentFree
	g.curve.Keys[0].Out = 3
	if err := v.saveKeys(g); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	_, c := v.clip("panKeys")
	if c.Keys[0].At != 70560001 || c.Keys[1].At != 141120001 || !c.Keys[0].Bezier || c.Keys[0].Out != 3 {
		t.Fatal(c.Keys)
	}
	compiled, err := sequence.Decode(v.program.Binary(), "curve")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		at := media.Second + 1 + media.Second*media.Tick(i)/100
		got := compiled.Evaluate(nil, at)
		want := g.curve.Eval(1 + float32(i)/100)
		if len(got) != 1 || got[0].Value-want > 1e-6 || got[0].Value-want < -1e-6 {
			t.Fatal(at, want, got)
		}
	}
	if err := v.saveKeys(g); err == nil {
		t.Fatal("late curve gesture accepted")
	}
	if err := v.doc.Binding.Undo(); err != nil || v.doc.Dirty() {
		t.Fatal("undo", err)
	}
}

func TestAirlockMarkerGroupTransaction(t *testing.T) {
	src, err := os.ReadFile("../../../examples/last-signal/assets/airlock.aesequence")
	if err != nil {
		t.Fatal(err)
	}
	v := openTimeline(t, string(src))
	shift := func(id string, at media.Tick) {
		t.Helper()
		v.markerDialog(id)
		q := v.ed.TakeQuestions()
		if len(q) != 1 {
			t.Fatal(q)
		}
		args := slices.Clone(q[0].Values)
		args[1] = fmt.Sprint(at)
		q[0].Submit(args)
		v.refresh()
	}
	want := media.Second * 7 / 4
	shift("gate", want)
	if v.editErr != nil || v.issue != nil {
		t.Fatalf("move: %v %v", v.editErr, v.issue)
	}
	for _, id := range []string{"release", "gate"} {
		if got := tickOf(findTimelineNode(v.source, id), "at"); got != want {
			t.Fatalf("%s moved to %d", id, got)
		}
	}
	edited := bytes.Clone(v.doc.Source.Code.Bytes())
	if err := v.doc.Binding.Undo(); err != nil || v.doc.Dirty() || !bytes.Equal(v.doc.Source.Code.Bytes(), src) {
		t.Fatal("group undo", err)
	}
	if err := v.doc.Binding.Redo(); err != nil || !bytes.Equal(v.doc.Source.Code.Bytes(), edited) {
		t.Fatal("group redo", err)
	}
	v.refresh()
	rev := v.rev
	shift("release", 6*media.Second)
	if v.editErr == nil || v.rev != rev || !bytes.Equal(v.doc.Source.Code.Bytes(), edited) {
		t.Fatal("collision with reward must leave timeline intact")
	}
}
