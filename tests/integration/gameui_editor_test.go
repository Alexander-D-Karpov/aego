package integration

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/modules/gameui"
	screen "go.akarpov.ru/aego/modules/gameui/editor"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

func TestGameUIStationProjects(t *testing.T) {
	check := func(t *testing.T, root string, scale float32) {
		t.Helper()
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
			t.Fatal("missing station scene")
		}
		pc := session.App.Play()
		if err = pc.Start(level); err != nil {
			t.Fatal(err)
		}
		sc := pc.Scene()
		node := sc.Find(sc.Root(), "Console")
		pc.Tick(1.0 / 60)
		u, ok := scene.Get[gameui.UIRoot](sc, node)
		if !ok || u.Scale != scale {
			t.Fatalf("reopened station root %+v, want scale %g", u, scale)
		}
		host := gameui.Of(pc.World())
		if host == nil || host.Inspect(node).Buttons == 0 {
			t.Fatal("station screen did not mount")
		}
		if err := host.ScreenError(node); err != nil {
			t.Fatal(err)
		}
		if sc.ID(node).String() != "14000000000000000000000000001002" {
			t.Fatal("the exported station lost its node identity")
		}
		pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 1280, Y: 720})
		in := session.Engine.Input()
		in.BeginFrame()
		in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
		pc.Tick(1.0 / 60)
		in.BeginFrame()
		in.ApplyKeyUp(input.KeyEnter, 0, 0)
		pc.Tick(1.0 / 60)
		if x := sc.Local(node).Position.X; x != -2 {
			t.Fatal("the selected button failed to move the console", x)
		}
		pc.Stop()
		if err := ed.Docs.Save(level.ID); err != nil {
			t.Fatal(err)
		}
	}
	if downloads := os.Getenv("AEGO_STATION_DOWNLOADS"); downloads != "" {
		for _, lang := range []string{"en", "ru"} {
			for _, variant := range []string{"original", "current"} {
				t.Run(lang+"/"+variant, func(t *testing.T) {
					zipFile, err := zip.OpenReader(filepath.Join(downloads, lang, variant+".zip"))
					if err != nil {
						t.Fatal(err)
					}
					defer zipFile.Close()
					root := t.TempDir()
					if err := os.CopyFS(root, zipFile); err != nil {
						t.Fatal(err)
					}
					scale := float32(1)
					if variant == "current" {
						scale = 1.125
					}
					check(t, root, scale)
					check(t, root, scale)
					t.Logf("station %s/%s checked", lang, variant)
				})
			}
		}
		return
	}
	src := "../../modules/gameui/res/docs/try/UIRoot"
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(src+".assets")); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile(src + ".aes")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "scripts", "demo")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.aes"), code, 0644); err != nil {
		t.Fatal(err)
	}
	check(t, root, 1)
}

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
		if !ok || err != nil {
			t.Fatalf("working document: %v (%+v)", err, d.WorkingPreview)
		}
		left, _ := ids.ParseNodeID("14100000000000000000000000000003")
		if e, exists := doc.Lookup(left); !exists || e.Action != want {
			t.Fatalf("expected %s on %s, got %q", want, left, e.Action)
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
	if ed.GameProbe == nil {
		t.Fatal("missing Game View inspection provider")
	}
	probe := ed.GameProbe(pc.World())
	if probe == nil {
		t.Fatal("unavailable UI inspector")
	}
	if host == nil || host.Inspect(node).Buttons != 6 {
		t.Fatal("Play failed to mount the two directions, language, settings and both co-op buttons")
	}
	pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 1280, Y: 720})
	in := session.Engine.Input()
	in.BeginFrame()
	in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
	pc.Tick(1.0 / 60)
	in.BeginFrame()
	in.ApplyKeyUp(input.KeyEnter, 0, 0)
	pc.Tick(1.0 / 60)
	if len(host.Receipts()) == 0 {
		t.Fatal("no live interaction trace")
	}
	probe.Close()
	if host.Receipts() != nil {
		t.Fatal("trace retained after inspection")
	}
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

func TestGameUIScreenEditorSeekAcrossMenu(t *testing.T) {
	p, err := project.Load(copyExample(t, "ui-coop"))
	if err != nil {
		t.Fatal(err)
	}
	session, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.Step()
	pc := session.App.Play()
	pc.SetKeyEvery(1)
	if err = pc.Start(session.App.Context().Docs.Find("scenes/main.aescene")); err != nil {
		t.Fatal(err)
	}
	defer pc.Stop()
	pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 1280, Y: 720})
	in := session.Engine.Input()
	frame := func(k input.Scancode, press bool) {
		in.BeginFrame()
		if k != 0 {
			if press {
				in.ApplyKeyDown(k, 0, 0, false)
			} else {
				in.ApplyKeyUp(k, 0, 0)
			}
		}
		pc.Tick(1. / 60)
	}
	tap := func(k input.Scancode) { frame(k, true); frame(k, false) }
	frame(0, false)
	tap(input.KeyRight)
	tap(input.KeyEnter)
	check := func(pauses int, health float32) {
		t.Helper()
		sc := pc.Scene()
		root := sc.Find(sc.Root(), "Console")
		if got := pc.World().Time.PauseCount(); got != pauses {
			t.Fatalf("expected %d pause owners, got %d frame %d", pauses, got, pc.Timeline().Cursor)
		}
		for _, e := range gameui.Of(pc.World()).Elements(root) {
			if e.Element.Lo == 0x20 {
				if e.Value != health {
					t.Fatal("damage count", e.Value, health)
				}
				return
			}
		}
		t.Fatal("missing health")
	}
	check(0, 7)
	tap(input.KeyP)
	for range 10 {
		frame(0, false)
	}
	tap(input.KeyF10)
	during := pc.Timeline().Cursor
	check(2, 7)
	tap(input.KeyF10)
	tap(input.KeyP)
	for range 10 {
		frame(0, false)
	}
	check(0, 7)
	end := pc.Timeline().Cursor
	for _, target := range []struct {
		index, pauses int
		hp            float32
	}{{during, 2, 7}, {2, 0, 8}, {end, 0, 7}, {during, 2, 7}, {end, 0, 7}} {
		if err := pc.Seek(target.index); err != nil {
			t.Fatal(err)
		}
		check(target.pauses, target.hp)
	}
	t.Logf("timeline %+v", pc.Timeline())
}

func TestGameUIScreenWorkingLanguages(t *testing.T) {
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
	const path = "assets/station.aeloc"
	id := assetAt(t, ed, path)
	d, err := ed.OpenAsset(id)
	if err != nil || d.Source == nil {
		t.Fatalf("open catalog: %v", err)
	}
	original := bytes.Clone(d.Source.Code.Bytes())
	updated := bytes.Replace(original, []byte("Signal Station"), []byte("Night Shift"), 1)
	if err = screen.ApplyCatalog(ed, d, d.Source.Code.Rev(), updated); err != nil {
		t.Fatal(err)
	}
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for d.WorkingPreview.Pending && time.Now().Before(deadline) {
			session.Step()
			time.Sleep(time.Millisecond)
		}
		table, err := asset.ProjectCatalog(ed.Loader)
		if err != nil || table == nil || table.Entries[0].Translations["en"].Forms["other"] != want {
			t.Fatalf("wanted %q, %v, preview %+v", want, err, d.WorkingPreview)
		}
	}
	wait("Night Shift")
	pc := session.App.Play()
	if err = pc.Start(level); err != nil {
		t.Fatal(err)
	}
	pc.Tick(1.0 / 60)
	h := gameui.Of(pc.World())
	if got := h.Translate("station.title", nil); got.Text != "Night Shift" {
		t.Fatalf("stale translation %+v", got)
	}
	pc.Stop()
	if err = d.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	wait("Signal Station")
	if err = d.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	wait("Night Shift")
	if readRel(t, ed, path) != string(original) {
		t.Fatal("preview saved the source")
	}
	if err = ed.Docs.SaveAsset(d); err != nil {
		t.Fatal(err)
	}
	if readRel(t, ed, path) != string(updated) {
		t.Fatal("missing saved translation")
	}
}

func TestGameUIScreenImportProblems(t *testing.T) {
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
	const path = "assets/console.aeui"
	id := assetAt(t, ed, path)
	file := filepath.Join(root, path)
	base, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const missing = "14100000000000000000000000000099"
	broken := bytes.Replace(base, []byte("14100000000000000000000000000003"), []byte(missing), 1)
	for _, step := range []struct {
		src []byte
		bad bool
	}{{broken, true}, {base, false}} {
		if err := os.WriteFile(file, step.src, 0644); err != nil {
			t.Fatal(err)
		}
		batch, err := ed.Pipeline.Import(id)
		if err != nil || len(batch.Retry) != 0 || (batch.Failed[id] != nil) != step.bad {
			t.Fatalf("import %+v %v", batch, err)
		}
		problems, _ := ed.Problems.Collect()
		found := false
		for _, issue := range problems {
			if issue.Code != gameui.CodeDocument || issue.Subject.Asset != id {
				continue
			}
			if !issue.BlocksPlay || issue.Subject.File != path || !bytes.Contains([]byte(issue.Message), []byte(missing)) {
				t.Fatalf("incomplete problem %+v", issue)
			}
			found = true
		}
		if found != step.bad {
			t.Fatalf("broken=%v, problems %+v", step.bad, problems)
		}
	}
}
