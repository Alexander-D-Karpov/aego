package scripteditor

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/source"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestSettingCompletionReplacesOnlyFirstLiteral(t *testing.T) {
	st := settings.New()
	for _, d := range []settings.Desc{
		{Owner: "display", ID: "display.frameLimit", Flags: settings.User, Kind: schema.KindInt64, Default: schema.Int64(60)},
		{Owner: "display", ID: "display.fixed", Flags: settings.Project, Kind: schema.KindInt64, Default: schema.Int64(30)},
		{Owner: "display", ID: "display.fullscreen", Flags: settings.User, Kind: schema.KindBool, Default: schema.Bool(false)},
	} {
		if _, err := st.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	const src = `settings.SetInt("display.foo", 144)`
	c := code.New([]byte(src))
	c.SetCursor(strings.Index(src, "foo")+1, false)
	p := &Panel{doc: &document.ScriptDocument{Code: c}, host: &Host{d: Deps{Settings: st, SettingKeys: settings.ScriptKeys{Module: "aego/settings", Accepts: func(fn string, d *settings.Desc) bool {
		return fn == "SetInt" && d.Kind == schema.KindInt64 && d.Flags.Has(settings.User)
	}}}}}
	arg := langsvc.StringArgument{Module: "aego/settings", Function: "SetInt", Value: "display.foo", Span: source.Span{Start: uint32(strings.Index(src, "\"")), End: uint32(strings.LastIndex(src, "\"") + 1)}}
	if !p.completeSetting(arg) || len(p.comp.view) != 1 {
		t.Fatal(p.comp)
	}
	p.accept(0)
	if got := string(c.Bytes()); got != `settings.SetInt("display.frameLimit", 144)` {
		t.Fatal(got)
	}
}

func TestSettingKeysUseAnalyzedCall(t *testing.T) {
	const path = "scripts/options/options.aes"
	const src = `package options
import "demo/optionsapi"
func Configure(){
 optionsapi.Limit("display.frameLimit",144)
}`
	r := bind.NewManifest()
	bind.Proc2(r.Module("demo/optionsapi"), "Limit", func(*bind.Ctx, string, int64) {})
	if err := r.Freeze(); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(workspace.Config{Root: t.TempDir(), Module: "game", Bindings: r.Table()})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetOverlay(path, []byte(src))
	lang := langsvc.New(ws, nil)
	st := settings.New()
	const key = "display.frameLimit"
	if _, err := st.Register(settings.Desc{Owner: "display", ID: key, Kind: schema.KindInt64, Default: schema.Int64(60), HasMin: true, Max: 1000, HasMax: true, Unit: "fps", Flags: settings.Project | settings.User}); err != nil {
		t.Fatal(err)
	}
	var opened []string
	nav := &context.Editor{ShowDocs: func(page, query string) { opened = append(opened, page+"/"+query) }}
	host := NewHost(lang)
	host.d = Deps{Settings: st, DefaultsPreview: func(k settings.Key) string {
		if k != st.Key(key) {
			t.Fatal(k)
		}
		return "Web · 36"
	}, SettingKeys: settings.ScriptKeys{Module: "demo/optionsapi", Guide: "graphics", Accepts: func(name string, d *settings.Desc) bool { return name == "Limit" && d.Kind == schema.KindInt64 }}, Nav: nav, ShowSetting: func(id string) { opened = append(opened, id) }}
	c := code.New([]byte(src))
	c.SetCursor(strings.Index(src, key)+6, false)
	p := &Panel{host: host, doc: &document.ScriptDocument{Path: path, Code: c}, snap: lang.Refresh(), snapRev: c.Rev()}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	for _, scan := range []input.Scancode{input.KeyF1, input.KeyF12, input.KeyB} {
		in := new(input.State)
		in.ApplyKeyDown(scan, 0, 0, false)
		ui.Begin(in, mathx.Vec2{X: 440, Y: 320}, 1)
		p.command(ui, scan == input.KeyB, false, false)
		ui.End()
	}
	if got := strings.Join(opened, ","); got != "graphics/"+key+","+key+","+key {
		t.Fatalf("destinations: %s", got)
	}
	h := hoverState{off: c.Cursor()}
	if !p.settingHover(&h) || !strings.Contains(h.info.Doc, "60") {
		t.Fatal(h.info)
	}
	k := st.Key(key)
	before := p.describeAt(c.Cursor())
	if err := st.SetProject(map[settings.Key]schema.Value{k: schema.Int64(90)}); err != nil {
		t.Fatal(err)
	}
	tx := st.Begin()
	if err := tx.Set(k, schema.Int64(120)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Apply(); err != nil {
		t.Fatal(err)
	}
	if err := st.Override(k, schema.Int64(165)); err != nil {
		t.Fatal(err)
	}
	if !p.settingHover(&h) {
		t.Fatal("no hover after a live update")
	}
	for _, value := range []string{"165", "60", "90", "120", "0 … 1000 fps", "Web · 36"} {
		if !strings.Contains(h.info.Doc, value) {
			t.Fatalf("missing layer %s in %s", value, h.info.Doc)
		}
	}
	if before.source == p.hoverSource() {
		t.Fatal("tooltip cache survived settings change")
	}
	accepts := host.d.SettingKeys.Accepts
	host.d.SettingKeys.Accepts = func(string, *settings.Desc) bool { return false }
	if p.settingHover(&h) {
		t.Fatal("incompatible accessor")
	}
	host.d.SettingKeys.Accepts = accepts
	c.ReplaceSelection("x")
	if p.settingHover(&h) {
		t.Fatal("stale source opened saved setting")
	}
}

func TestSettingRenameAfterEdit(t *testing.T) {
	const path = "scripts/options/options.aes"
	const old = "display.fps"
	const current = "display.frameLimit"
	const src = "package options\nimport \"demo/config\"\nfunc Configure(){ config.Limit(\"display.fps\", 144) }"
	root := t.TempDir()
	b := bind.NewManifest()
	bind.Proc2(b.Module("demo/config"), "Limit", func(*bind.Ctx, string, int64) {})
	if err := b.Freeze(); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(workspace.Config{Root: root, Module: "game", Bindings: b.Table()})
	if err != nil {
		t.Fatal(err)
	}
	jobs := &queuedAnalysisJobs{}
	h := NewHost(langsvc.New(ws, jobs))
	h.dock = edws.New(root, nil)
	st := settings.New()
	if _, err := st.Register(settings.Desc{Owner: "display", ID: current, Former: []string{old}, Kind: schema.KindInt64, Default: schema.Int64(60)}); err != nil {
		t.Fatal(err)
	}
	var destinations []string
	h.d.Settings = st
	h.d.SettingKeys = settings.ScriptKeys{Module: "demo/config", Guide: "settings", Accepts: func(fn string, d *settings.Desc) bool { return fn == "Limit" && d.Kind == schema.KindInt64 }}
	h.d.Nav = &context.Editor{ShowDocs: func(page, query string) { destinations = append(destinations, page+"/"+query) }}
	c := code.New([]byte(strings.Replace(src, old, current, 1)))
	p := h.show(&document.ScriptDocument{Path: path, Code: c})
	defer p.releaseDoc()
	h.active = p
	h.dock.Focus(p.ID())
	pos := strings.Index(src, old)
	c.Replace(pos, len(current), old)
	c.SetCursor(pos+len(old), false)
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	state := new(input.State)
	state.ApplyKeyDown(input.KeyF1, 0, 0, false)
	size := mathx.Vec2{X: 440, Y: 320}
	ui.Begin(state, size, 1)
	p.command(ui, false, false, false)
	ui.End()
	if len(destinations) != 0 || h.pendingNavigation == nil {
		t.Fatal("F1 didn't wait for the edited source", destinations)
	}
	jobs.completeWork(t)
	jobs.deliver(t)
	ui.Begin(new(input.State), size, 1)
	p.finishNavigation(ui)
	ui.End()
	if strings.Join(destinations, ",") != "settings/"+current || string(c.Bytes()) != src {
		t.Fatal(destinations, string(c.Bytes()))
	}
	hover := hoverState{off: c.Cursor()}
	if !p.settingHover(&hover) || !strings.Contains(hover.info.Doc, current) {
		t.Fatal(hover.info)
	}
	p.requestCompletion(nil)
	jobs.completeWork(t)
	jobs.deliver(t)
	if !p.comp.open || len(p.comp.view) != 1 || p.comp.items[p.comp.view[0]].Insert != current {
		t.Fatal("replacement missing", p.comp)
	}
	p.accept(0)
	if got := string(c.Bytes()); got != strings.Replace(src, old, current, 1) {
		t.Fatal(got)
	}
}
