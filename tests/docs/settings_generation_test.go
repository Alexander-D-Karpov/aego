//go:build !aego_runtime

package docs_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/engine/docs"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/defaults"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bind/manifest"
	"go.akarpov.ru/aego/sdk"
)

type settingsFixture struct {
	doc       *project.Project
	id        string
	want      int64
	extension bool
}

type sdkOptions struct{ fault string }

func (sdkOptions) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "relay", Version: "1.0.0"} }
func (o sdkOptions) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{ID: "relay.delay", Title: "Delay", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(4), Flags: sdk.SettingProject | sdk.SettingUser})
	for _, d := range invalidSettings("relay", o.fault) {
		sdk.Setting(r, d)
	}
	return nil
}

// Add the invalid field to its actual owner, so an unrelated owner mismatch cannot satisfy the check.
type invalidDisplay struct {
	module.Module
	fault string
}

func (m invalidDisplay) Register(r *module.Registry) error {
	if err := m.Module.Register(r); err != nil {
		return err
	}
	for _, d := range invalidSettings(m.Info().ID, m.fault) {
		r.Setting(d)
	}
	return nil
}

func invalidSettings(owner, fault string) []settings.Desc {
	a := settings.Desc{ID: owner + ".alpha", Kind: schema.KindInt64}
	b := settings.Desc{ID: owner + ".beta", Kind: schema.KindInt64}
	switch fault {
	case "duplicate":
		b.ID = a.ID
	case "type":
		b.Default = schema.Bool(true)
	case "cycle":
		a.DependsOn = []string{b.ID}
		b.DependsOn = []string{a.ID}
	default:
		return nil
	}
	return []settings.Desc{a, b}
}

func (inputs settingsFixture) load(fault string, types *scene.Types, bindings *bind.Registry) (*module.Manifest, error) {
	opts := assembly.Options{Seed: 1, Testing: true}
	mods, err := builtin.Default().Modules(opts)
	if err != nil {
		return nil, err
	}
	if inputs.extension {
		mods = append(mods, sdk.Adapt(sdkOptions{fault}))
	} else if fault != "" {
		for i, m := range mods {
			if m.Info().ID == "display" {
				mods[i] = invalidDisplay{m, fault}
			}
		}
	}
	return module.Load(types, bindings, mods...)
}

func settingsInputs(t *testing.T, current, extension, live bool) settingsFixture {
	t.Helper()
	doc, err := project.Create(t.TempDir(), "Settings", extension)
	if err != nil {
		t.Fatal(err)
	}
	id := "display.frameLimit"
	if extension {
		id = "relay.delay"
	}
	owner, field, _ := strings.Cut(id, ".")
	block := &aetext.Node{Head: owner}
	block.SetField(field, aetext.Int(30))
	doc.Settings = &aetext.Node{Head: settings.ProjectHead, Blocks: []*aetext.Node{block}}
	want := int64(30)
	if current {
		doc.Override("web", id, aetext.Int(50))
		want = 50
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	doc, err = project.Load(doc.Root)
	if err != nil {
		t.Fatal(err)
	}
	if live {
		want += 1
		if current {
			doc.Override("web", id, aetext.Int(want))
		} else {
			doc.Settings.Blocks[0].SetField(field, aetext.Int(want))
		}
	}
	return settingsFixture{doc, id, want, extension}
}

func TestGeneratedSettingsReferences(t *testing.T) {
	for _, version := range []string{"legacy", "current"} {
		for _, provider := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := version + "/" + provider + "/" + source
				t.Run(name, func(t *testing.T) {
					inputs := settingsInputs(t, version == "current", provider == "extension", source == "live")
					path := inputs.doc.FilePath()
					before, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					snapshot := inputs.doc.Revision()
					first := inputs.generate(t)
					if !bytes.Equal(first, inputs.generate(t)) {
						t.Fatal("second generation differs")
					}
					t.Logf("schema %s/repeat checked", name)
					for _, fault := range []struct{ kind, reason string }{{"duplicate", "registered twice"}, {"type", "default of kind"}, {"cycle", "dependency cycle"}} {
						types, err := assembly.NewTypes()
						if err != nil {
							t.Fatal(err)
						}
						m, err := inputs.load(fault.kind, types, bind.NewManifest())
						if m != nil || err == nil || !strings.Contains(err.Error(), fault.reason) {
							t.Fatalf("%s: %v", fault.kind, err)
						}
						t.Logf("schema %s/%s checked", name, fault.kind)
					}
					after, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(after, before) || inputs.doc.Revision() != snapshot {
						t.Fatal("registry modified project", err)
					}
				})
			}
		}
	}
}

func (inputs settingsFixture) generate(t *testing.T) []byte {
	t.Helper()
	types, err := assembly.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	bindings := bind.NewManifest()
	m, err := inputs.load("", types, bindings)
	if err != nil {
		t.Fatal(err)
	}
	st, err := m.NewSettings()
	if err != nil {
		t.Fatal(err)
	}
	bm, err := manifest.FromRegistry(bindings, types.Schema())
	if err != nil {
		t.Fatal(err)
	}
	r := docs.FromManifest(bm, types.Schema(), m)
	providers := m.Provided(settings.ScriptKeysKind)
	if len(providers) != 1 {
		t.Fatal(providers)
	}
	keys := providers[0].Value.(settings.ScriptKeys)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	buf.Write(manifest.Encode(bm))
	res, err := (defaults.Layer{Store: st, Project: inputs.doc, Base: st.ProjectSource(inputs.doc.Settings), ID: "web"}).Resolve()
	if err != nil {
		t.Fatal(err)
	}
	k := st.Key(inputs.id)
	if res.Values[k].I != inputs.want {
		t.Fatal("selected wrong defaults", res.Values[k], inputs.want)
	}
	if err := enc.Encode([]any{inputs.id, res.Values[k].I, res.Origins[k]}); err != nil {
		t.Fatal(err)
	}
	count := 0
	st.Each(func(k settings.Key, d *settings.Desc) {
		id := docs.SettingPrefix + d.ID
		entry, ok := r.Get(id)
		if !ok || entry.Field == nil || entry.Owner != d.Owner || st.Version(k) < 1 {
			t.Fatalf("missing reference %s", id)
		}
		var accessors []string
		for _, f := range r.All() {
			if name, ok := strings.CutPrefix(f.ID, keys.Module+"."); ok && f.Kind == docs.Function && keys.Accepts(name, d) {
				accessors = append(accessors, name)
			}
		}
		if len(accessors) == 0 {
			t.Fatalf("no script surface for %s", id)
		}
		var hits []string
		found := false
		for _, hit := range r.Search(d.ID, 10) {
			hits = append(hits, hit.ID)
			found = found || hit.ID == id
		}
		if !found {
			t.Errorf("search missed %s", id)
		}
		if err := enc.Encode([]any{id, st.Version(k), d.Flags, d.Kind, d.DependsOn, hits, accessors, entry.Title, entry.Body, entry.Field}); err != nil {
			t.Fatal(err)
		}
		count++
	})
	if count == 0 {
		t.Fatal("empty registry")
	}
	t.Logf("generated %d settings", count)
	return buf.Bytes()
}
