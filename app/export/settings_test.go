package export

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/script/bind"
)

func TestTargetDefaultsRoundTrip(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Output", false)
	if err != nil {
		t.Fatal(err)
	}
	p.MainScene = ids.NewAssetID()
	b := project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("Web mobile")
	p.Builds = []project.BuildPreset{b}
	const scale = "display.renderScale"
	const limit = "display.frameLimit"
	const vsync = "display.vsync"
	p.Settings, err = aetext.Parse([]byte("defaults {\n display {\n renderScale=0.95\n frameLimit=120\n }\n}\n"), "game")
	if err != nil {
		t.Fatal(err)
	}
	p.Override("desktop", scale, aetext.Float64(1.1))
	p.Override("web", limit, aetext.Int(0))
	p.Override("web", "display.preset", aetext.Ident("Low"))
	p.Override("web", vsync, aetext.Ident("off"))
	p.Override(b.ID, scale, aetext.Float64(.75))
	if err = p.Save(); err != nil {
		t.Fatal(err)
	}
	ref := p.Revision()
	p, err = project.Load(p.Root)
	if err != nil || p.Revision() != ref {
		t.Fatal(err, "preset reopen")
	}
	types, err := assembly.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	man, err := builtin.Runtime().Load(types, bind.New(), assembly.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secs, err := man.LoadSections(p.Block, project.CoreBlocks...)
	if err != nil {
		t.Fatal(err)
	}
	snap := &Snapshot{idx: asset.NewIndex()}
	before := snap.identity(p, "web", "release", Options{})
	if before == snap.identity(p, "web", "release", Options{PresetID: b.ID}) {
		t.Fatal("build selection absent from input digest")
	}
	for _, tc := range []struct {
		target, build, source string
		want                  float64
		fps                   int64
	}{
		{"linux", "", "desktop", 1.1, 120}, {"web", "", "Low", .65, 0}, {"web", b.ID, b.ID, .75, 0},
	} {
		dest, err := ParseTarget(tc.target)
		if err != nil {
			t.Fatal(err)
		}
		j := job{p: p, t: dest, opt: Options{PresetID: tc.build}, rep: &Report{}, profile: bundle.Release}
		if err = j.projectDefaults(man, secs); err != nil {
			t.Fatal(err)
		}
		buf, err := bundle.EncodeData(&bundle.Data{Engine: engine.Version, Target: dest.String(), Profile: bundle.Release, Game: j.game(), Index: snap.idx})
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(buf, []byte("settingOverrides")) || bytes.Contains(buf, []byte(b.ID)) {
			t.Fatal("leaked unused overrides")
		}
		data, err := bundle.DecodeData(buf, "game")
		if err != nil {
			t.Fatal(err)
		}
		player, err := man.NewSettings()
		if err != nil {
			t.Fatal(err)
		}
		player.Freeze()
		player.LoadProject(data.Game.Defaults, "game")
		k := player.Key(scale)
		if player.Float(k) != tc.want || player.Int(player.Key(limit)) != tc.fps || j.rep.DefaultSources[scale] != tc.source || p.Revision() != ref {
			t.Fatalf("%+v got %.3f fps=%d origins=%v", tc, player.Float(k), player.Int(player.Key(limit)), j.rep.DefaultSources)
		}
		if err = player.LoadProfile([]byte("profile version=1 {\n display {\n renderScale=0.9\n }\n}\n"), "player"); err != nil || player.Float(k) != .9 || player.Source(k) != settings.LayerUser {
			t.Fatal("profile", err)
		}
		if err = player.Override(k, schema.Float64(.8)); err != nil || player.Float(k) != .8 || player.Source(k) != settings.LayerSession {
			t.Fatal("session", err)
		}
	}
	p.Override(b.ID, "ext.missing", aetext.Bool(true))
	unknown := job{p: p, t: Target{OS: "js"}, opt: Options{PresetID: b.ID}}
	if err = unknown.projectDefaults(man, secs); err == nil {
		t.Fatal("export silently discarded an override")
	}
	p.Inherit(b.ID, "ext.missing")
	p.Override(b.ID, limit, aetext.Float64(1.25))
	j := job{p: p, t: Target{OS: "js"}, opt: Options{PresetID: b.ID}}
	if err = j.projectDefaults(man, secs); err == nil {
		t.Fatal("export accepted fractional frame limit")
	}
}
