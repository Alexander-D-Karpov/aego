//go:build !js

package integration

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type scaleOptions struct{}

func (scaleOptions) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "terrain", Version: "1.0.0"} }
func (scaleOptions) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{
		ID: "terrain.detail", Title: "Detail", Kind: sdk.SettingFloat,
		Default: sdk.SettingFloatValue(1), Flags: sdk.SettingProject | sdk.SettingUser,
		Presets: map[string]sdk.SettingValue{"Low": sdk.SettingFloatValue(.75)},
	})
	return nil
}

func TestSettingLayers(t *testing.T) { settingsVariants(t, checkSettingLayers) }

func checkSettingLayers(t *testing.T, name string, current, extension, live bool) {
	doc, _ := settingsExample(t, current)
	diskRevision := doc.Revision()
	var mods []sdk.Module
	id, quality := "display.renderScale", .65
	if extension {
		id, quality = "terrain.detail", .75
		mods = []sdk.Module{scaleOptions{}}
	}
	build := project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("Preview")
	doc.Builds = append(doc.Builds, build)
	doc.Override("desktop", id, aetext.Float64(1.5))
	doc.Override("web", id, aetext.Float64(1.25))
	doc.Override("web", "display.preset", aetext.Ident("Low"))
	doc.Override(build.ID, id, aetext.Float64(1.125))
	load := func() *project.Project {
		t.Helper()
		p, err := project.Load(doc.Root)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if !live {
		if err := doc.Save(); err != nil {
			t.Fatal(err)
		}
		doc = load()
	}
	revision := doc.Revision()
	checkCLI := func(layer, source string, want float64) {
		t.Helper()
		var buf, stderr bytes.Buffer
		args := []string{"project", "get", "defaults", "--layer", layer, "--search", id, "--json"}
		if rc := agent.Main(doc, args, &buf, &stderr, agent.Options{Mods: mods}); rc != 0 {
			t.Fatal(layer, rc, buf.String(), stderr.String())
		}
		var out struct {
			Revision string
			Value    map[string]struct{ Source, Effective, Explicit string }
		}
		if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		v := out.Value[id]
		got, err := strconv.ParseFloat(v.Effective, 64)
		if err != nil || got != want || v.Source != source || out.Revision != revision || layer == "web" && v.Explicit != "1.25" {
			t.Fatalf("%s %s: %+v, want %g from %s, rev=%s", name, id, out, want, source, revision)
		}
	}
	checkCLI("desktop", "desktop", 1.5)
	checkCLI("web", "Low", quality)
	checkCLI(build.ID, build.ID, 1.125)

	checkEditor := func() {
		e, err := edit.Open(doc, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, mods...)
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		e.Step()
		panel, ok := e.App.Workspace().Panel(projectsettings.ID)
		if !ok {
			t.Fatal("missing settings panel")
		}
		p := panel.(*projectsettings.Panel)
		s := e.Settings
		k := s.Key(id)
		if !p.FocusSetting(id) || s.Float(k) != 1.5 || s.Source(k) != settings.LayerProject {
			t.Fatal("desktop setting", id, s.Float(k))
		}
		applyPlayerLayers(t, s, k)
		hint := projectedit.SettingHint(s, k, p.DefaultsPreview(k))
		for _, value := range []string{"Desktop · 1.5", "Web (Low) · " + s.FormatValue(k, sdk.SettingFloatValue(quality)), " · 1.75", " · 1.875"} {
			if !strings.Contains(hint, value) {
				t.Fatalf("missing %q in %q", value, hint)
			}
		}
	}
	checkEditor()
	kit, err := agent.NewKit(doc, agent.Options{Mods: mods})
	if err != nil {
		t.Fatal(err)
	}
	st, err := kit.Modules.NewSettings()
	if err != nil {
		t.Fatal(err)
	}
	st.Freeze()
	st.LoadProject(doc.Settings, project.FileName)
	for _, target := range []struct {
		platform, build string
		value           float64
	}{
		{"desktop", "", 1.5}, {"web", "", quality}, {"web", build.ID, 1.125},
	} {
		resolved, err := st.Resolve(st.ProjectValues(), doc.OverrideBlock(target.platform), doc.OverrideBlock(target.build))
		if err != nil || len(resolved.Unavailable) > 0 {
			t.Fatal(err, resolved.Unavailable)
		}
		data := settingsBundle(t, target.platform, st.ProjectNode(resolved.Values))
		func() {
			g, err := player.Open(player.Config{Headless: true, NoProfile: true, Logger: log.Nop(), FrameTime: 1.0 / 60, Bundle: data}, sdk.AdaptAll(mods)...)
			if err != nil {
				t.Fatal(err)
			}
			defer g.Close()
			k := g.Settings.Key(id)
			if !g.Step() || g.Settings.Float(k) != target.value || g.Settings.Source(k) != settings.LayerProject {
				t.Fatal(target, id, g.Settings.Float(k), g.Engine.Err())
			}
			applyPlayerLayers(t, g.Settings, k)
		}()
	}
	checkCLI("desktop", "desktop", 1.5)
	if doc.Revision() != revision || live && load().Revision() != diskRevision {
		t.Fatal("authoring layers changed")
	}
	for _, step := range []string{"desktop", "web", "quality", "preset", "user", "session"} {
		t.Logf("layers %s/%s checked", name, step)
	}
}

func applyPlayerLayers(t *testing.T, s *settings.Store, k settings.Key) {
	t.Helper()
	d := s.Edit()
	if err := d.Set(k, sdk.SettingFloatValue(1.75)); err != nil {
		t.Fatal(err)
	}
	if err := d.Apply(); err != nil {
		t.Fatal(err)
	}
	if s.Float(k) != 1.75 || s.Source(k) != settings.LayerUser {
		t.Fatal("profile", s.Float(k))
	}
	if err := s.Override(k, sdk.SettingFloatValue(1.875)); err != nil || s.Source(k) != settings.LayerSession || s.Float(k) != 1.875 {
		t.Fatal("session", err, s.Float(k))
	}
	if err := s.ClearOverride(k); err != nil || s.Float(k) != 1.75 {
		t.Fatal("clear", err)
	}
	if err := s.Override(k, sdk.SettingFloatValue(1.875)); err != nil {
		t.Fatal(err)
	}
}

func settingsBundle(t *testing.T, target string, defaults *aetext.Node) *player.Bundle {
	t.Helper()
	doc, err := aetext.Parse([]byte("scene version=1 { node \"54494c30303300000000000000000001\" name=\"Route\" {} }"), "main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	data := aetext.EncodeAESC(doc)
	id := ids.AssetID{Lo: 1}
	raw, err := pakfs.Build([]pakfs.InputFile{{Path: "artifacts/start", AssetID: id, Kind: asset.ArtScene, Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := pakfs.OpenBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	name := hex.EncodeToString(archive.TableHash[:]) + ".aepak"
	game := bundle.Game{Module: "weather", Name: "Weather", Version: "1", MainScene: id, Defaults: defaults, Window: bundle.Window{Width: 320, Height: 180}}
	d := &bundle.Data{Engine: "test", Profile: bundle.Release, Target: target, Game: game, Index: asset.NewIndex(), Archive: name}
	item := asset.Artifact{Path: bundle.ArtifactPath("start"), Kind: asset.ArtScene, Size: int64(len(data)), Hash: hex.EncodeToString(archive.Entries[0].SHA256[:8])}
	d.Index.Put(asset.Entry{ID: id, Kind: asset.ArtScene, Artifacts: []asset.Artifact{item}})
	manifest, err := bundle.EncodeData(d)
	if err != nil {
		t.Fatal(err)
	}
	return &player.Bundle{Manifest: manifest, Files: map[string][]byte{name: raw}}
}
