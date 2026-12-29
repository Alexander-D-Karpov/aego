package projectsettings

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func targetPanel(t *testing.T) *Panel {
	t.Helper()
	doc, err := project.Create(t.TempDir(), "Layered", false)
	if err != nil {
		t.Fatal(err)
	}
	doc.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("Mobile")}
	if err = doc.Save(); err != nil {
		t.Fatal(err)
	}
	st := es.New()
	both := es.User | es.Project
	for _, d := range []es.Desc{
		{ID: "vendor.limit", Former: []string{"vendor.oldLimit"}, Owner: "vendor", Category: es.CategoryDisplay, Default: schema.Int64(60), Kind: schema.KindInt64, Flags: both},
		{ID: "vendor.effects", Owner: "vendor", Category: es.CategoryGraphics, Default: schema.Bool(true), Kind: schema.KindBool, Flags: both | es.Restart},
		{ID: "vendor.quality", Owner: "vendor", Category: es.CategoryGraphics, Kind: schema.KindEnum, Preset: true, Flags: both, Choices: []es.Choice{{Name: "Low", Value: schema.Enum(0)}, {Name: es.PresetCustom, Value: schema.Enum(1)}}},
		{ID: "vendor.scale", Owner: "vendor", Category: es.CategoryGraphics, Kind: schema.KindFloat64, Default: schema.Float64(1), Flags: both, Presets: map[string]schema.Value{"Low": schema.Float64(.5)}},
		{ID: "vendor.keys", Owner: "vendor", Category: es.CategoryInput, Kind: schema.KindList, Default: es.Strings("Key.A"), Flags: both | es.Controls},
	} {
		if _, err = st.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	st.Freeze()
	st.Start()
	p := New(Deps{Project: doc, Settings: st})
	p.reset()
	return p
}

func TestLayerHistoryAndProvenance(t *testing.T) {
	p := targetPanel(t)
	st := p.d.Settings
	limit, scale := st.Key("vendor.limit"), st.Key("vendor.scale")
	put := func(id, key string, val schema.Value) {
		p.layer = id
		k := st.Key(key)
		if err := p.putDefault(k, val); err != nil {
			t.Fatal(err)
		}
		p.scopeFilter = 1
		if !p.hasValue(k) || !p.inScope(k) {
			t.Fatal("missed explicit edit", id, key)
		}
	}
	before := p.d.Project.Revision()
	b := p.work.Builds[0]
	put("", "vendor.limit", schema.Int64(120))
	put("desktop", "vendor.limit", schema.Int64(0))
	put("desktop", "vendor.keys", es.Strings())
	put("web", "vendor.effects", schema.Bool(false))
	put("web", "vendor.quality", schema.Enum(0))
	put(b.ID, "vendor.scale", schema.Float64(.75))
	if !strings.Contains(p.resetHint(scale), "0.5") {
		t.Fatal("wrong inherited result", p.resetHint(scale))
	}
	p.touch()
	p.apply()
	if p.err != "" || p.dirty || st.Source(limit) != es.LayerProject || st.Int(limit) != 0 || p.proj[limit].I != 120 {
		t.Fatal("commit", p.err, p.proj, st.Int(limit))
	}
	saved := p.d.Project.Revision()
	verify := func() {
		file, err := project.Load(p.d.Project.Root)
		if err != nil || file.Revision() != saved {
			t.Fatal("save/reopen", err)
		}
		w, err := p.resolve(b.ID)
		if err != nil || w.Values[scale].F != .75 || w.Origins[scale] != b.ID || w.Values[st.Key("vendor.effects")].I != 0 {
			t.Fatal("web", err, w)
		}
		d, err := p.resolve("desktop")
		keys := d.Values[st.Key("vendor.keys")]
		if err != nil || keys.Kind != schema.KindList || len(keys.List) != 0 || d.Values[limit].I != 0 {
			t.Fatal("desktop", err, d)
		}
	}
	verify()
	p.Undo()
	if p.err != "" || !p.CanRedo() || p.d.Project.Revision() != before || st.Int(limit) != 60 {
		t.Fatal("undo", p.err, st.Int(limit))
	}
	p.Redo()
	verify()
	p.layer = b.ID
	p.inherit(scale)
	p.touch()
	p.apply()
	if v, err := p.resolve(b.ID); err != nil || v.Values[scale].F != .5 || v.Origins[scale] != "Low" {
		t.Fatal("inherit", p.err, err, v)
	}
}

func TestTopicNavigation(t *testing.T) {
	tr := i18n.Default()
	defer tr.SetLanguage(tr.Language())
	for _, lang := range []string{"en", "ru"} {
		tr.SetLanguage(lang)
		for _, style := range []theme.Theme{theme.Editor(), theme.Light()} {
			p := targetPanel(t)
			for _, st := range []*es.Store{p.d.Settings, nil} {
				p.d.Settings = st
				p.reset()
				if !p.FocusSetting("window.title") || p.page != "group/display" || p.flash == "" {
					t.Fatal("window link")
				}
				for _, width := range []float32{275, 780} {
					ui := core.New(text.NewFont(14, 1, 18, 14))
					ui.Theme = style
					in := new(input.State)
					r := mathx.Rect{W: width, H: 440}
					seen := map[string]bool{}
					for _, pg := range p.navigation(p.pages()) {
						if pg.id == "registry" {
							continue
						}
						if pg.title == "" || pg.icon == "" || seen[pg.id] {
							t.Fatal(pg.id, pg.title)
						}
						seen[pg.id] = true
						p.Show(pg.id)
						p.compareLayers = true
						p.peer = "web"
						ui.Begin(in, mathx.Vec2{X: r.W, Y: r.H}, 1)
						ui.PushCursor(core.Cursor{W: r.W, RowH: style.RowHeight})
						p.Draw(&services.Frame{UI: ui}, r)
						ui.PopCursor()
						ui.End()
						in.BeginFrame()
						if p.content == 0 || p.dirty {
							t.Fatalf("%s %.0f empty or mutated %s", lang, width, pg.id)
						}
					}
					if len(seen) != 15 {
						t.Fatal(seen)
					}
				}
			}
		}
	}
}

func TestSettingsPreview(t *testing.T) {
	tr := i18n.Default()
	defer tr.SetLanguage(tr.Language())
	tr.SetLanguage("en")
	p := targetPanel(t)
	k := p.d.Settings.Key("vendor.limit")
	b := p.work.Builds[0]
	rev := p.d.Project.Revision()
	for id, value := range map[string]int64{"": 120, "desktop": 0, "web": 42, b.ID: 36} {
		p.layer = id
		if err := p.putDefault(k, schema.Int64(value)); err != nil {
			t.Fatal(err)
		}
	}
	p.touch()
	p.layer = b.ID
	before := p.work.Revision()
	if !p.FocusSetting("vendor.oldLimit") || p.HelpKey() != "vendor.limit" || p.flash == "" {
		t.Fatal("former key did not reveal current setting")
	}
	p.layer = b.ID
	for _, want := range []string{"Project · 120", "Desktop · 0", "Web · 42", b.Name + " · web · 36", "Unapplied defaults"} {
		if hint := p.DefaultsPreview(k); !strings.Contains(hint, want) {
			t.Fatalf("missing %q from %q", want, hint)
		}
	}
	if !p.FocusSetting("vendor.limit") || !p.dirty || p.work.Revision() != before || p.d.Project.Revision() != rev || p.d.Settings.Int(k) != 60 {
		t.Fatal("opening draft changed settings")
	}
	p.apply()
	got := p.DefaultsPreview(k)
	if p.err != "" || strings.Contains(got, "Unapplied defaults") || !strings.Contains(got, "Project · 120") || !strings.Contains(got, "Desktop · 0") || p.d.Settings.Int(k) != 0 {
		t.Fatal(got, p.err)
	}
}

func TestBuildQualityAndOverrides(t *testing.T) {
	p := targetPanel(t)
	st := p.d.Settings
	quality, scale := st.Key("vendor.quality"), st.Key("vendor.scale")
	b := p.work.Builds[0]
	p.layer = b.ID
	put := func(k es.Key, v schema.Value) {
		t.Helper()
		if err := p.putDefault(k, v); err != nil {
			t.Fatal(err)
		}
	}
	put(scale, schema.Float64(.8))
	put(quality, schema.Enum(0))
	result, err := p.resolve(b.ID)
	if err != nil || result.Origins[quality] != b.ID || result.Values[scale].F != .8 || result.Origins[scale] != b.ID {
		t.Fatal(result, err)
	}
	p.inherit(scale)
	p.touch()
	p.apply()
	if p.err != "" {
		t.Fatal(p.err)
	}
	result, err = p.resolve(b.ID)
	if err != nil || result.Values[scale].F != .5 || result.Origins[scale] != "Low" {
		t.Fatal("saved quality", result, err)
	}
	web, err := p.resolve("web")
	if err != nil || web.Origins[scale] != "" || web.Origins[quality] != "" {
		t.Fatal("leaked into platform", web, err)
	}
	p.Undo()
	if p.err != "" || p.d.Project.OverrideBlock(b.ID) != nil {
		t.Fatal("undo", p.err)
	}
	p.Redo()
	if p.err != "" || p.d.Project.OverrideBlock(b.ID) == nil {
		t.Fatal("redo", p.err)
	}
	p.layer = b.ID
	p.inherit(quality)
	if result, err = p.resolve(b.ID); err != nil || result.Origins[scale] != "" || result.Origins[quality] != "" {
		t.Fatal("inherited quality", result, err)
	}
}
