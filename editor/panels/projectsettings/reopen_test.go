package projectsettings

import (
	"bytes"
	"fmt"
	"testing"

	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type routing struct{ version int }

func (m routing) Info() module.Info {
	return module.Info{ID: "routing", Version: fmt.Sprintf("%d.0.0", m.version), Builtin: true}
}
func (m routing) options() []settings.Desc {
	limit := settings.Desc{ID: "routing.limit", Kind: schema.KindInt64, Default: schema.Int64(8), Flags: settings.Project, Title: "Limit"}
	if m.version == 1 {
		limit.ID = "routing.count"
	} else {
		limit.Former = []string{"routing.count"}
	}
	return []settings.Desc{
		limit,
		{ID: "routing.enabled", Kind: schema.KindBool, Default: schema.Bool(true), Flags: settings.Project, Title: "Enabled"},
		{ID: "routing.routes", Kind: schema.KindList, Default: settings.Strings("north"), Flags: settings.Project, Title: "Routes"},
	}
}
func upgradeRoutes(n *aetext.Node, from, to int) error {
	if from != 1 || to != 2 {
		return fmt.Errorf("unexpected migration %d to %d", from, to)
	}
	if v, ok := n.Field("count"); ok {
		n.RemoveField("count")
		n.SetField("limit", v)
	}
	return nil
}
func (m routing) Register(r *module.Registry) error {
	for _, d := range m.options() {
		r.Setting(d)
	}
	if m.version == 2 {
		r.SettingsVersion(2, upgradeRoutes)
	}
	return nil
}

type routePlugin struct{ routing }

func (m routePlugin) Info() sdk.ModuleInfo {
	info := m.routing.Info()
	info.Builtin = false
	return info
}
func (m routePlugin) Register(r *sdk.Registry) error {
	for _, d := range m.options() {
		sdk.Setting(r, d)
	}
	if m.version == 2 {
		sdk.SettingsVersion(r, 2, upgradeRoutes)
	}
	return nil
}

type routeFixture struct {
	name            string
	doc             *project.Project
	extension, live bool
}

func routes(t *testing.T, check func(*testing.T, routeFixture)) {
	for _, format := range []string{"legacy", "current"} {
		for _, owner := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := format + "/" + owner + "/" + source
				t.Run(name, func(t *testing.T) {
					doc, err := project.Create(t.TempDir(), "Routing", owner == "extension")
					if err != nil {
						t.Fatal(err)
					}
					if format == "current" {
						doc.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("Demo")}
						doc.Override("web", "routing.enabled", aetext.Bool(true))
					}
					if err = doc.Save(); err != nil {
						t.Fatal(err)
					}
					check(t, routeFixture{name, doc, owner == "extension", source == "live"})
				})
			}
		}
	}
}
func (f routeFixture) open(t *testing.T, version int) *Panel {
	t.Helper()
	var mods []module.Module
	if version > 0 {
		m := routing{version}
		if f.extension {
			mods = append(mods, sdk.Adapt(routePlugin{m}))
		} else {
			mods = append(mods, m)
		}
	}
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := module.Load(types, nil, mods...)
	if err != nil {
		t.Fatal(err)
	}
	st, err := manifest.NewSettings()
	if err != nil {
		t.Fatal(err)
	}
	st.Freeze()
	doc, err := project.Load(f.doc.Root)
	if err != nil {
		t.Fatal(err)
	}
	st.LoadProject(doc.Settings, project.FileName)
	resolved, err := st.Resolve(st.ProjectValues(), doc.OverrideBlock("desktop"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.SetProject(resolved.Values); err != nil {
		t.Fatal(err)
	}
	if len(st.Diagnostics()) != 0 {
		t.Fatal(st.Diagnostics())
	}
	st.Start()
	p := New(Deps{Project: doc, Settings: st, Manifest: manifest})
	p.reset()
	return p
}

func (f routeFixture) change(t *testing.T, p *Panel, version int, check func(*Panel)) *Panel {
	t.Helper()
	p.touch()
	if f.live {
		disk, err := project.Load(f.doc.Root)
		if err != nil || disk.Revision() != p.d.Project.Revision() || !p.dirty {
			t.Fatal("wrong draft state", err, p.err)
		}
		check(p)
	}
	p.apply()
	if p.err != "" || p.dirty {
		t.Fatal("apply", p.err)
	}
	reopened := f.open(t, version)
	check(reopened)
	return reopened
}

func TestSettingPresence(t *testing.T) {
	routes(t, func(t *testing.T, f routeFixture) {
		p := f.open(t, 2)
		baseValues := map[string]schema.Value{"routing.enabled": schema.Bool(true), "routing.limit": schema.Int64(32), "routing.routes": settings.Strings("west", "east")}
		zeros := map[string]schema.Value{"routing.enabled": schema.Bool(false), "routing.limit": schema.Int64(0), "routing.routes": settings.Strings()}
		verify := func(values map[string]schema.Value, origin string) func(*Panel) {
			return func(p *Panel) {
				p.layer = "desktop"
				result, err := p.resolve(p.layer)
				if err != nil {
					t.Fatal(err)
				}
				for id, want := range values {
					k := p.d.Settings.Key(id)
					if k == 0 || p.hasValue(k) != (origin == p.layer) || result.Origins[k] != origin || !settings.Equal(result.Values[k], want) {
						t.Fatalf("%s, origin %q, got %+v", id, origin, result)
					}
					if !p.dirty && !settings.Equal(p.d.Settings.Value(k), want) {
						t.Fatalf("reopened %s: %+v", id, p.d.Settings.Value(k))
					}
				}
			}
		}
		put := func(layer string, values map[string]schema.Value) {
			p.layer = layer
			for _, id := range []string{"routing.enabled", "routing.limit", "routing.routes"} {
				if err := p.putDefault(p.d.Settings.Key(id), values[id]); err != nil {
					t.Fatal(err)
				}
			}
		}
		put("", baseValues)
		p = f.change(t, p, 2, verify(baseValues, "project"))
		t.Logf("presence %s/inherit checked", f.name)
		put("desktop", zeros)
		p = f.change(t, p, 2, verify(zeros, "desktop"))
		for _, key := range []string{"false", "zero", "empty"} {
			t.Logf("presence %s/%s checked", f.name, key)
		}
		p.layer = "desktop"
		for id := range zeros {
			p.inherit(p.d.Settings.Key(id))
		}
		p = f.change(t, p, 2, verify(baseValues, "project"))
		if p.d.Project.OverrideBlock("desktop") != nil {
			t.Fatal("empty override block survived reset")
		}
		t.Logf("presence %s/reset checked", f.name)
	})
}

func TestSettingProviderReload(t *testing.T) {
	routes(t, func(t *testing.T, f routeFixture) {
		doc, err := project.Load(f.doc.Root)
		if err != nil {
			t.Fatal(err)
		}
		doc.Settings, err = aetext.Parse([]byte("defaults {\n routing mode=road {\n future=42\n branch {\n tags=[]\n }\n }\n}\n"), project.FileName)
		if err != nil {
			t.Fatal(err)
		}
		if err = doc.Save(); err != nil {
			t.Fatal(err)
		}
		p := f.open(t, 1)
		if !p.FocusSetting("routing.count") {
			t.Fatal("missing original field")
		}
		put := func(id string, v schema.Value) {
			p.layer = ""
			if err := p.putDefault(p.d.Settings.Key(id), v); err != nil {
				t.Fatal(err)
			}
		}
		verify := func(id string, version int) func(*Panel) {
			return func(p *Panel) {
				s := p.d.Settings
				k := s.Key(id)
				if k == 0 || s.Version(k) != version || p.proj[k].I != 17 || !p.FocusSetting("routing.count") || p.HelpKey() != id {
					t.Fatal("wrong field", id, p.HelpKey(), p.proj)
				}
				data := aetext.Write(s.ProjectNode(p.proj))
				for _, part := range []string{"mode=road", "future=42", "branch {", "tags=[]"} {
					if !bytes.Contains(data, []byte(part)) {
						t.Fatalf("lost %s in %s", part, data)
					}
				}
			}
		}
		put("routing.count", schema.Int64(17))
		f.change(t, p, 1, verify("routing.count", 1))
		t.Logf("provider %s/add checked", f.name)
		p = f.open(t, 2)
		verify("routing.limit", 2)(p)
		put("routing.enabled", schema.Bool(false))
		p = f.change(t, p, 2, verify("routing.limit", 2))
		migrated := aetext.Write(p.d.Project.Settings)
		if !bytes.Contains(migrated, []byte("version=2")) || bytes.Contains(migrated, []byte("count=")) {
			t.Fatal(string(migrated))
		}
		t.Logf("provider %s/migrate checked", f.name)
		p = f.open(t, 0)
		p.work.Window.Title = "Offline"
		f.change(t, p, 0, func(p *Panel) {
			if p.FocusSetting("routing.limit") || !bytes.Equal(aetext.Write(p.d.Settings.ProjectNode(p.proj)), migrated) {
				t.Fatal("disabled provider modified settings")
			}
		})
		t.Logf("provider %s/remove checked", f.name)
		p = f.open(t, 2)
		verify("routing.limit", 2)(p)
		if p.d.Settings.Bool(p.d.Settings.Key("routing.enabled")) || p.d.Project.Window.Title != "Offline" || !bytes.Equal(migrated, aetext.Write(p.d.Project.Settings)) {
			t.Fatal("restored project diverged")
		}
		t.Logf("provider %s/restore checked", f.name)
	})
}
