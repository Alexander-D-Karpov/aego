package integration

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/docs"
	"go.akarpov.ru/aego/editor/panels/problems"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/editor/panels/search"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type relayOptions struct{}

func (relayOptions) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "relay", Version: "1.0.0"} }
func (relayOptions) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{ID: "relay.delay", Former: []string{"relay.previous"}, Kind: sdk.SettingInt, Default: sdk.SettingIntValue(12), Title: "Relay delay", Category: "Network", HasMin: true, HasMax: true, Min: 0, Max: 60, Flags: sdk.SettingProject | sdk.SettingUser})
	return nil
}

func TestSettingsLookup(t *testing.T) {
	settingsVariants(t, checkSettingsLookup)
}

func settingsVariants(t *testing.T, check func(*testing.T, string, bool, bool, bool)) {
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

func settingsExample(t *testing.T, current bool) (*project.Project, []byte) {
	t.Helper()
	t.Setenv("AEGO_LANG", "en")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	data, err := os.ReadFile("../../examples/native-settings/project.aego")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, project.FileName), data, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if current {
		doc.Override("desktop", "display.frameLimit", aetext.Int(92))
		doc.Override("web", "display.frameLimit", aetext.Int(50))
		doc.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("QA")}
		if err = doc.Save(); err != nil {
			t.Fatal(err)
		}
		doc, err = project.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		data, err = os.ReadFile(doc.FilePath())
		if err != nil {
			t.Fatal(err)
		}
	}
	return doc, data
}

func checkSettingsLookup(t *testing.T, name string, current, extension, live bool) {
	doc, data := settingsExample(t, current)
	var mods []sdk.Module
	id, former, ref := "render2d.pixelsPerUnit", "render.pixelsPerUnit", "section/render2d.pixelsPerUnit"
	if extension {
		mods = []sdk.Module{relayOptions{}}
		id, former, ref = "relay.delay", "relay.previous", "setting/relay.delay"
	}
	s, err := edit.Open(doc, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, mods...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	w := s.App.Workspace()
	panel, _ := w.Panel(projectsettings.ID)
	p := panel.(*projectsettings.Panel)
	if live {
		addAnimationEvent(t, s, p)
		w.Tree.Restore()
		s.Step()
	}
	for _, item := range []struct{ key, query, want string }{
		{"en", "Dialogue speed", "narrative.rate"},
		{"ru", "Скорость вывода реплик", "narrative.rate"},
		{"id", id, id}, {"former", former, id},
	} {
		s.App.Context().ShowSettings("project")
		s.Step()
		if err := s.App.Context().Commands.Run(search.CommandOpen); err != nil {
			t.Fatal(err)
		}
		s.Step()
		push(t, s, typed(item.query)...)
		s.Step()
		push(t, s, key(input.KeyEnter, 0)...)
		s.Step()
		if !w.Visible(projectsettings.ID) || p.HelpKey() != item.want || w.Focused() != projectsettings.ID {
			t.Fatalf("search %q selected %q in %s, expected %s", item.query, p.HelpKey(), w.Focused(), item.want)
		}
		if item.want == "narrative.rate" {
			k := s.Settings.Key(item.want)
			if hint := projectedit.SettingHint(s.Settings, k, p.DefaultsPreview(k)); !strings.Contains(hint, "0 … 240") || !strings.Contains(hint, "34") {
				t.Fatal(hint)
			}
		}
		t.Logf("lookup %s/%s checked", name, item.key)
	}
	if !p.FocusSetting(former) || p.HelpKey() != id {
		t.Fatal("unresolved former name", former)
	}
	push(t, s, key(input.KeyF1, 0)...)
	s.Step()
	help, _ := w.Panel(docs.ID)
	if got := help.(*docs.Panel).Current(); !w.Visible(docs.ID) || got != ref {
		t.Fatalf("F1 opened %q in %s instead of %q", got, w.Focused(), ref)
	}
	t.Logf("lookup %s/f1 checked", name)
	const limit = "display.frameLimit"
	if err := s.Settings.LoadProfile([]byte("profile version=1 {\n display {\n frameLimit=\"bad\"\n }\n}\n"), "profile"); err != nil {
		t.Fatal(err)
	}
	w.Focus(workspace.Problems)
	s.Step()
	pr, _ := w.Panel(workspace.Problems)
	pr.(*problems.Panel).Focus(limit)
	s.Step()
	push(t, s, key(input.KeyHome, 0)...)
	push(t, s, key(input.KeyEnter, 0)...)
	s.Step()
	if !w.Visible(projectsettings.ID) || p.HelpKey() != limit {
		t.Fatalf("diagnostic opened %q in %s, problems: %v", p.HelpKey(), w.Focused(), s.Settings.Diagnostics())
	}
	k := s.Settings.Key(limit)
	preview := p.DefaultsPreview(k)
	if hint := projectedit.SettingHint(s.Settings, k, preview); !strings.Contains(hint, "0 … 1000 fps") || current && (!strings.Contains(preview, "92") || !strings.Contains(preview, "50")) {
		t.Fatal(hint)
	}
	if after, err := os.ReadFile(doc.FilePath()); err != nil || !bytes.Equal(data, after) || p.CanUndo() != live {
		t.Fatal("lookup changed saved or draft settings", err)
	}
	t.Logf("lookup %s/problem checked", name)
}
