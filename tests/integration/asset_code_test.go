package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/editor/core/workspace"
	exportpanel "go.akarpov.ru/aego/editor/panels/export"
	"go.akarpov.ru/aego/editor/panels/references"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type relayArchive struct {
	Backup asset.Ref[asset.Dialogue] `aego:"backup,asset=dialogue"`
}

type archiveModule struct{}

func (archiveModule) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "archive", Version: "1.0.0"} }
func (archiveModule) Register(r *sdk.Registry) error {
	return sdk.Component[relayArchive](r, sdk.Name("archive.Relay")).Err()
}

func TestCodeBuildReport(t *testing.T) {
	defer i18n.Default().SetLanguage(i18n.Default().Language())
	assetVariants(t, checkBuildLocation)
}

func assetVariants(t *testing.T, check func(*testing.T, string, bool, bool, bool)) {
	t.Helper()
	for _, format := range []string{"legacy", "current"} {
		for _, provider := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := format + "/" + provider + "/" + source
				t.Run(name, func(t *testing.T) {
					check(t, name, format == "current", provider == "extension", source == "live")
				})
			}
		}
	}
}

func assetCodeSession(t *testing.T, current, extension, live bool) *edit.Session {
	t.Helper()
	return openAssetProject(t, copyExample(t, "last-signal"), current, extension, live)
}

func openAssetProject(t *testing.T, root string, current, extension, live bool) *edit.Session {
	t.Helper()
	const src = "scripts/radio/receiver.aes"
	lang := "en"
	if extension != live {
		lang = "ru"
	}
	t.Setenv("AEGO_LANG", lang)
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if current {
		p.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release", Split: true}.Duplicate("QA")}
		if err := p.Save(); err != nil {
			t.Fatal(err)
		}
		p, err = project.Load(root)
		if err != nil || len(p.Builds) != 1 {
			t.Fatal("reopen", err)
		}
	}
	var modules []sdk.Module
	if extension {
		modules = append(modules, archiveModule{})
		path := filepath.Join(root, "scenes/main.aescene")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before := []byte(`name="Receiver" {`)
		if !bytes.Contains(data, before) {
			t.Fatal("missing receiver")
		}
		data = bytes.Replace(data, before, []byte(`name="Receiver" {
    component "archive.Relay" { backup=asset("15000000000000000000000000000006") }`), 1)
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, _, _, _ := openCodeFixture(t, p, src, src, modules...)
	return s
}

func checkBuildLocation(t *testing.T, name string, current, extension, live bool) {
	const src = "scripts/radio/receiver.aes"
	s := assetCodeSession(t, current, extension, live)
	ctx := s.App.Context()
	id, ok := ctx.Pipeline.Lookup("assets/relays.aedialogue")
	if !ok {
		t.Fatal("missing dialogue")
	}
	if live {
		td, ok := ctx.Scene().Registry().ByName("signal.radio.Receiver")
		if !ok {
			t.Fatal("missing Receiver")
		}
		fd, ok := td.Field("Contact")
		if !ok {
			t.Fatal("missing Contact")
		}
		node := ctx.Scene().ID(ctx.Scene().Find(ctx.Scene().Root(), "Receiver"))
		if err := ctx.Props().Set(nil, []ids.NodeID{node}, td.ID, fd.ID, schema.Asset(id)); err != nil || !ctx.Doc().Dirty() {
			t.Fatal("live edit", err)
		}
	}
	build := services.ExportReport{Out: t.TempDir(), Assets: []services.ExportAsset{{ID: id, Path: "assets/relays.aedialogue", Bundle: "core", Stored: 824, Startup: 357, Parent: s.Project.MainScene}, {ID: s.Project.MainScene, Path: "scenes/main.aescene", Root: "startup"}}}
	verifyBuildNavigation(t, s, src, build)
	checkRefs := func(dirty bool) {
		t.Helper()
		var backup, contact, repairs bool
		for _, hit := range s.App.References().Find(id) {
			if hit.Ref.Path != "scenes/main.aescene" {
				continue
			}
			if hit.Dirty != dirty || hit.Err != nil {
				t.Fatalf("wrong source %+v", hit)
			}
			for _, place := range hit.Places {
				field := strings.ToLower(place.String())
				backup = backup || strings.Contains(field, "backup")
				contact = contact || strings.Contains(field, "contact")
				repairs = repairs || strings.Contains(field, "repairs")
			}
		}
		if !repairs || backup != extension || contact != dirty {
			t.Fatalf("backup=%t contact=%t repairs=%t, got %+v", backup, contact, repairs, s.App.References().Find(id))
		}
	}
	checkRefs(live)
	if live {
		if err := ctx.Undo(); err != nil || ctx.Doc().Dirty() {
			t.Fatal("undo", err)
		}
		checkRefs(false)
	}
	checkLinkRevision(t, s, name, extension, live, id, build)
	for _, route := range []string{"project", "inspector", "use", "build"} {
		t.Logf("navigation %s/%s checked", name, route)
	}
}

func checkLinkRevision(t *testing.T, s *edit.Session, name string, extension, live bool, to ids.AssetID, build services.ExportReport) {
	t.Helper()
	ctx := s.App.Context()
	g := s.App.References()
	scene, ok := ctx.Pipeline.Lookup("scenes/main.aescene")
	if !ok {
		t.Fatal("missing scene")
	}
	from, ok := ctx.Pipeline.Lookup("assets/operator.aedialogue")
	if !ok {
		t.Fatal("missing contact")
	}
	node := ctx.Scene().ID(ctx.Scene().Find(ctx.Scene().Root(), "Receiver"))
	field := "Contact"
	owner := "signal.radio.Receiver"
	if extension {
		owner, field = "archive.Relay", "backup"
		from, to = to, from
	}
	td, ok := ctx.Scene().Registry().ByName(owner)
	if !ok {
		t.Fatal(owner)
	}
	fd, ok := td.Field(field)
	if !ok {
		t.Fatal(field)
	}
	change := func(asset ids.AssetID) {
		if err := ctx.Props().Set(nil, []ids.NodeID{node}, td.ID, fd.ID, schema.Asset(asset)); err != nil {
			t.Fatal(err)
		}
	}
	var publish func()
	queue := tasks.New(tasks.Deps{Submit: func(fn func()) { fn() }, OnMain: func(fn func()) { publish = fn }})
	lookup := references.New(references.Deps{Pipeline: ctx.Pipeline, Refs: g, Tasks: queue})
	lookup.Show(from, nil)
	queue.Tick()
	if publish == nil {
		t.Fatal("missing pending page for the original scene")
	}
	if live {
		change(to)
		from, to = to, from
	}
	before := g.Refresh()
	check := func(want ids.AssetID, dirty bool) {
		t.Helper()
		fresh := refs.New(ctx)
		for _, view := range []*refs.Service{g, fresh} {
			out, err := view.Requires(scene)
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range []ids.AssetID{from, to} {
				for i, hits := range [][]refs.Hit{out, view.Find(target)} {
					key := target
					if i == 1 {
						key = scene
					}
					n := 0
					for _, hit := range hits {
						if hit.Ref.Asset != key {
							continue
						}
						if hit.Err != nil || hit.Dirty != dirty {
							t.Fatal(hit)
						}
						for _, place := range hit.Places {
							if strings.EqualFold(place.Field, field) {
								n++
							}
						}
					}
					if n > 1 || (n == 1) != (target == want) {
						t.Fatalf("%s direction %d wanted %s on %s, got %+v", field, i, want, target, hits)
					}
				}
			}
		}
	}
	check(from, live)
	change(to)
	if g.Refresh() <= before {
		t.Fatal("missed edit")
	}
	check(to, true)
	report, _ := s.App.Workspace().Panel(exportpanel.ID)
	assets, _ := s.App.Workspace().Panel(references.ID)
	panel := assets.(*references.Panel)
	panel.Show(to, nil)
	build.Assets = []services.ExportAsset{{ID: to, Path: g.Source(to).Path, Bundle: "core", Stored: 824}}
	report.(*exportpanel.Panel).ShowReport("host", exportpanel.Development, build, "")
	if !strings.Contains(panel.BuildInfo(), i18n.Tr("editor.export.profile.development", "Development")) {
		t.Fatal(panel.BuildInfo())
	}
	check(to, true)
	edited := g.Refresh()
	if err := ctx.Undo(); err != nil {
		t.Fatal(err)
	}
	if g.Refresh() <= edited {
		t.Fatal("missed undo")
	}
	publish()
	if queue.Busy() {
		t.Fatal("late results scheduled stale work")
	}
	check(from, live)
	if live {
		if err := ctx.Undo(); err != nil {
			t.Fatal(err)
		}
		check(to, false)
	}
	for _, step := range []string{"dirty", "profile", "undo", "clean"} {
		t.Logf("revision %s/%s checked", name, step)
	}
}

func verifyBuildNavigation(t *testing.T, s *edit.Session, src string, build services.ExportReport) {
	t.Helper()
	w := s.App.Workspace()
	pane, ok := w.Panel(exportpanel.ID)
	if !ok {
		t.Fatal("missing export panel")
	}
	report := pane.(*exportpanel.Panel)
	ctx := s.App.Context()
	id, err := ids.ParseAssetID("15000000000000000000000000000006")
	if err != nil {
		t.Fatal(err)
	}
	var expected services.ExportAsset
	for _, a := range build.Assets {
		if a.ID == id {
			expected = a
		}
	}
	if expected.Stored <= 0 || expected.Path != "assets/relays.aedialogue" {
		t.Fatal("missing dialogue row", expected)
	}
	report.ShowReport("web", exportpanel.Release, build, "")
	doc := ctx.Docs.Script(src)
	pos := bytes.Index(doc.Code.Bytes(), []byte("Repairs AssetRef"))
	if pos < 0 {
		t.Fatal("missing field")
	}
	ctx.Open(context.AtOffset(src, pos+3))
	until := time.Now().Add(10 * time.Second)
	for {
		s.Step()
		if _, rev := ctx.Code.LiveProblems(); rev != 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("code analysis did not finish")
		}
	}
	s.Step()
	d, ok := ctx.Commands.Get(scripteditor.CommandExportAsset)
	if !ok || d.Icon != "file.package" || !ctx.Commands.Enabled(scripteditor.CommandExportAsset) {
		t.Fatal("missing build command")
	}
	if err := ctx.Commands.Run(scripteditor.CommandExportAsset); err != nil {
		t.Fatal(err)
	}
	s.Step()
	hint := report.AssetHint(id)
	if !w.Visible(exportpanel.ID) || report.SelectedAsset() != id || !strings.Contains(hint, strconv.FormatInt(expected.Startup, 10)) || !strings.Contains(hint, strconv.FormatInt(expected.Stored, 10)) || !strings.Contains(hint, "scenes/main.aescene → assets/relays.aedialogue") || doc.Code.Dirty() {
		t.Fatalf("report %t selected %v hint %q", w.Visible(exportpanel.ID), report.SelectedAsset(), hint)
	}
	refTab, _ := w.Panel(references.ID)
	ref := refTab.(*references.Panel)
	requireAsset := func(source string) {
		t.Helper()
		if !w.Visible(references.ID) || ref.Target() != id || ref.BuildInfo() != hint || !strings.Contains(hint, i18n.Tr("editor.export.profile.release", "Release")) {
			t.Fatalf("%s opened %q, asset=%v, hint=%q", source, w.Focused(), ref.Target(), ref.BuildInfo())
		}
	}
	ctx.Open(context.AtOffset(src, pos+3))
	s.Step()
	push(t, s, key(input.KeyF12, input.ModShift)...)
	s.Step()
	requireAsset("Shift+F12")
	ref.Show(ids.AssetID{}, nil)
	ctx.Open(context.AssetAt("assets/relays.aedialogue"))
	s.Step()
	if err := ctx.Commands.Run(references.CommandFind); err != nil {
		t.Fatal(err)
	}
	s.Step()
	requireAsset("Assets")
	ref.Show(ids.AssetID{}, nil)
	ctx.Select(ctx.Scene().ID(ctx.Scene().Find(ctx.Scene().Root(), "Receiver")))
	w.Focus(workspace.Inspector)
	w.Tree.Maximize(workspace.Inspector)
	s.Step()
	s.App.Inspector().ScrollTo("signal.radio.Receiver")
	for range 4 {
		s.Step()
	}
	box, ok := s.App.Inspector().AssetFieldRect("Repairs")
	if !ok {
		t.Fatal("Repairs field not found")
	}
	s.App.Inspector().ScrollBy(center(box).Y - ctx.UI.Size().Y/3)
	s.Step()
	box, ok = s.App.Inspector().AssetFieldRect("Repairs")
	if !ok {
		t.Fatal("lost field after scrolling")
	}
	at := center(box)
	clickAt(t, s, at, input.MouseRight)
	menu, ok := ctx.UI.TopPopupRect()
	if !ok {
		t.Fatal("missing inspector menu", box, ctx.UI.Size())
	}
	th := ctx.UI.Theme
	clickAt(t, s, mathx.Vec2{X: menu.X + th.Padding + 15, Y: menu.Y + th.Padding + th.RowHeight/2}, input.MouseLeft)
	requireAsset("Inspector")
	w.Tree.Maximize(references.ID)
	s.Step()
	r, ok := w.Tree.PanelRect(references.ID)
	if !ok {
		t.Fatal("missing references")
	}
	click(t, s, mathx.V2(r.X+80, r.Y+th.Padding+2*(th.RowHeight+th.Spacing)+th.RowHeight/2))
	s.Step()
	if !w.Visible(exportpanel.ID) || w.Focused() != exportpanel.ID || report.SelectedAsset() != id {
		t.Fatalf("failed to return to report, focused %s", w.Focused())
	}
	w.Tree.Maximize(exportpanel.ID)
	s.Step()
	r, ok = w.Tree.PanelRect(exportpanel.ID)
	if !ok || r.W < 760 {
		t.Fatal("missing report", r)
	}
	selected := report.SelectedAssetRect()
	if selected.W <= 0 || !r.Contains(center(selected)) {
		t.Fatal("asset outside the visible area", selected, r)
	}
	ref.Show(ids.AssetID{}, nil)
	click(t, s, center(selected))
	s.Step()
	requireAsset("Report")
	hits := s.App.References().Find(id)
	found := false
	for _, hit := range hits {
		for _, place := range hit.Places {
			if hit.Ref.Path == "scenes/main.aescene" && strings.Contains(place.String(), "Repairs") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("missing field: %+v", hits)
	}
	if hits, err := s.App.References().Requires(id); err != nil || len(hits) < 3 {
		t.Fatalf("missing dependencies %+v, %v", hits, err)
	}
}

func checkStoppedAsset(t *testing.T, s *edit.Session, script string) {
	t.Helper()
	ctx := s.App.Context()
	d := s.Scripts.Debugger()
	st := d.Stopped()
	raw, ok := d.Asset(st.ID, d.Selected, "self.Repairs")
	expect, err := ids.ParseAssetID(raw)
	if !ok || err != nil || raw != "15000000000000000000000000000005" || d.FrameScript(st.ID, d.Selected) != "signal.radio.Receiver" {
		t.Fatal("wrong script or asset", d.FrameScript(st.ID, d.Selected), expect, ok)
	}
	refs, _ := s.App.Workspace().Panel(references.ID)
	panel := refs.(*references.Panel)
	run := func(id string) {
		t.Helper()
		if err := ctx.Commands.Run(id); err != nil {
			t.Fatal(err)
		}
		s.Step()
		s.Step()
	}
	verify := func(route string) {
		t.Helper()
		if !d.Waiting() || d.Stopped() != st || panel.Target() != expect || !s.App.Workspace().Visible(references.ID) || !ctx.Docs.Script(script).Dirty() {
			t.Fatalf("wrong %s link to %v at stop %d", route, panel.Target(), st.ID)
		}
		panel.Show(ids.AssetID{}, nil)
	}
	s.Step()
	s.Step()
	run("code.locals")
	if !ctx.UI.AnyPopup() {
		t.Fatal("missing local variables")
	}
	push(t, s, typed("self.Repairs")...)
	push(t, s, key(input.KeyEnter, input.ModShift)...)
	s.Step()
	verify("locals")
	ws := s.App.Workspace()
	pane, ok := ws.Panel(watch.ID)
	if !ok {
		t.Fatal("missing Watch")
	}
	watches := pane.(*watch.Panel)
	watches.SetExprs([]string{"$self.Repairs"})
	ws.Show(watch.ID)
	ws.Focus(watch.ID)
	s.Step()
	s.Step()
	r, visible := ws.Tree.PanelRect(watch.ID)
	if !visible {
		t.Fatal("Watch hidden")
	}
	th := ctx.UI.Theme
	click(t, s, mathx.V2(r.X+r.W-1.5*th.RowHeight-4, r.Y+th.Padding+1.5*th.RowHeight+th.Spacing))
	s.Step()
	verify("watch")
	watches.SetExprs(nil)
	at := bytes.Index(ctx.Docs.Script(script).Code.Bytes(), []byte("Repairs AssetRef"))
	ctx.Open(context.AtOffset(script, at+3))
	s.Step()
	s.Step()
	run("code.asset_references")
	for deadline := time.Now().Add(5 * time.Second); panel.Target().IsZero() && time.Now().Before(deadline); {
		s.Step()
		time.Sleep(time.Millisecond)
	}
	verify("declaration")
	ctx.Open(context.At(script, st.Stack[0].Line, 1))
	s.Step()
}
