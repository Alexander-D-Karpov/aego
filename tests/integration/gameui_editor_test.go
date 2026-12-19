package integration

import (
	"bytes"
	"testing"
	"time"

	"aego/app/edit"
	"aego/core/log"
	"aego/core/mathx"
	"aego/format/uidoc"
	"aego/modules/gameui"
	screen "aego/modules/gameui/editor"
	"aego/platform/input"
	"aego/project"
)

func TestGameUIScreenWorkingAssetInPlay(t *testing.T) {
	root := copyExample(t, "ui-coop")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	session, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.Step()
	ed := session.App.Context()
	level := ed.Docs.Find("scenes/main.aescene")
	if level == nil {
		t.Fatal("missing scene")
	}
	const path = "assets/console.aeui"
	id := assetAt(t, ed, path)
	d, err := ed.OpenAsset(id)
	if err != nil || d.Source == nil || d.Binding.PreviewSnapshot == nil {
		t.Fatal("open via assets", err, d)
	}
	data := d.Source.Code.Bytes()
	original := bytes.Clone(data)
	updated := bytes.Replace(data, []byte(`action="left"`), []byte(`action="right"`), 1)
	if err = screen.Apply(ed, d, d.Source.Code.Rev(), updated); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for d.WorkingPreview.Pending && time.Now().Before(deadline) {
			session.Step()
			time.Sleep(time.Millisecond)
		}
		if d.WorkingPreview.Pending || d.WorkingPreview.Error != "" {
			t.Fatalf("preview: %+v", d.WorkingPreview)
		}
	}
	wait()
	check := func(want string) {
		t.Helper()
		bin, ok := ed.Loader.UIDocument(id)
		doc, err := uidoc.Decode(bin, path)
		if !ok || err != nil || doc.Elements[2].Action != want {
			t.Fatalf("expected %s in working loader, got %+v, %v (%+v)", want, doc, err, d.WorkingPreview)
		}
		if readRel(t, ed, path) != string(original) {
			t.Fatal("preview wrote source")
		}
	}
	check("right")
	pc := session.App.Play()
	if err = pc.Start(level); err != nil {
		t.Fatal(err)
	}
	sc := pc.Scene()
	node := sc.Find(sc.Root(), "Console")
	pc.Tick(1.0 / 60)
	host := gameui.Of(pc.World())
	if host == nil || host.Inspect(node).Buttons != 3 {
		t.Fatal("Play failed to mount the two directions and the settings button")
	}
	pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 1280, Y: 720})
	in := session.Engine.Input()
	in.BeginFrame()
	in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
	pc.Tick(1.0 / 60)
	in.BeginFrame()
	in.ApplyKeyUp(input.KeyEnter, 0, 0)
	pc.Tick(1.0 / 60)
	if got := sc.Local(node).Position.X; got != 2 {
		t.Fatalf("Play used the wrong button or did not dispatch it, got x=%v, capture=%t, screen=%+v", got, pc.Captured(), host.Inspect(node))
	}
	pc.Stop()
	if host.Inspect(node).Buttons != 0 || !d.Dirty() {
		t.Fatal("Stop leaked UI or discarded edits")
	}
	if err = d.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	wait()
	check("left")
	if err = d.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	wait()
	check("right")
}
