//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/assembly/editors"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type relaySettings struct {
	Port int32
}
type relayModule struct{}

func (relayModule) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "relay", Version: "1.0.0"} }
func (relayModule) Register(r *sdk.Registry) error {
	if err := sdk.RegisterStruct[relaySettings](r, sdk.Name("relay.Options")); err != nil {
		return err
	}
	sdk.ProjectSection(r, sdk.SectionDesc[relaySettings]{ID: "relay", SettingsGroup: "group/network", Title: "Relay", Default: func() relaySettings { return relaySettings{Port: 9090} }})
	return nil
}

func TestProjectSettingsNative(t *testing.T) {
	for _, format := range []string{"legacy", "current"} {
		for _, lang := range []string{"ru", "en"} {
			for _, mode := range []string{"enabled", "missing-owner"} {
				t.Run(format+"/"+lang+"/"+mode, func(t *testing.T) { checkSettingsPages(t, format, lang, mode) })
			}
		}
	}
}

func checkSettingsPages(t *testing.T, format, lang, mode string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("AEGO_LANG", lang)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	// The unversioned weather section is preserved from the 0.13 native-settings example.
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
	if format == "current" {
		doc.Override("desktop", "display.frameLimit", aetext.Int(92))
		doc.Override("web", "display.frameLimit", aetext.Int(50))
		doc.Builds = []project.BuildPreset{project.BuildPreset{Target: "web", Mode: "release"}.Duplicate("QA")}
		if err = doc.Save(); err != nil {
			t.Fatal(err)
		}
		data, err = os.ReadFile(doc.FilePath())
		if err != nil {
			t.Fatal(err)
		}
		doc, err = project.Load(root)
		if err != nil {
			t.Fatal(err)
		}
	}
	rev := doc.Revision()
	if doc.Block("weather") == nil {
		t.Fatal("missing legacy weather section")
	}
	cat := builtin.Default()
	var mods []sdk.Module
	if mode == "enabled" {
		mods = []sdk.Module{relayModule{}}
	} else {
		cat = cat.Without("audio", "debug", "art", "physics", "gameplay", "narrative", "accessibility")
	}
	s, err := Open(doc, Config{Hidden: true, NoWatch: true, Width: 1440, Height: 960, Logger: log.Nop(), Catalog: editors.With(cat)}, mods...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.App.SetDensity(1)
	interopStep(t, s)
	panel, ok := s.App.Workspace().Panel(projectsettings.ID)
	if !ok {
		t.Fatal("missing project settings")
	}
	p := panel.(*projectsettings.Panel)
	if format == "current" && s.Settings.Int(s.Settings.Key("display.frameLimit")) != 92 {
		t.Fatal("desktop override not applied")
	}
	if mode == "enabled" {
		v, exists := module.SectionValue[relaySettings](s.Sections, "relay")
		if !exists || v.Port != 9090 {
			t.Fatal("extension section not active")
		}
	} else if _, exists := s.Sections.Desc("relay"); exists {
		t.Fatal("disabled extension is active")
	}
	r := interopMaximize(t, s, projectsettings.ID)
	ui := s.App.Context().UI
	if i18n.Default().Language() != lang {
		t.Fatal("wrong language")
	}
	screen := mathx.Rect{W: ui.Size().X, H: ui.Size().Y}
	seen := map[string]bool{}
	for _, ref := range p.Index() {
		if ref.Field != "" || ref.Page != "project" && !strings.HasPrefix(ref.Page, "group/") {
			continue
		}
		var at mathx.Vec2
		for _, label := range s.App.UIList().TestLabels(screen, ui.Font()) {
			if label.Text == ref.Label && label.Bounds.X < r.X+110 && artControlsInside(label.Bounds, label.Clip) {
				at = label.Bounds.Center()
				break
			}
		}
		if at.X == 0 || seen[ref.Page] {
			t.Fatalf("missing or duplicate page %s %q", ref.Page, ref.Label)
		}
		seen[ref.Page] = true
		interopClick(t, s, at.X, at.Y)
		interopStep(t, s)
		var content []string
		for _, label := range s.App.UIList().TestLabels(screen, ui.Font()) {
			if label.Clip.X > r.X+155 && r.Contains(label.Bounds.Center()) && label.Text != "" && artControlsInside(label.Bounds, label.Clip) {
				content = append(content, label.Text)
			}
		}
		page := strings.TrimPrefix(ref.Page, "group/")
		switch page {
		case "project":
			page = "general"
		case "simulation":
			page = "physics"
		case "navigation":
			page = "nav"
		case "network":
			page = "networking"
		}
		assertSettingsPage(t, s, page, lang, mode, content)
		t.Log("settings " + page + "/" + format + "/" + lang + "/" + mode + " checked")
	}
	if len(seen) != 15 {
		t.Fatal(seen)
	}
	after, err := os.ReadFile(doc.FilePath())
	if err != nil || !bytes.Equal(data, after) || doc.Revision() != rev || p.CanUndo() {
		t.Fatal("navigation mutated project", err)
	}
}

func assertSettingsPage(t *testing.T, s *Session, page, lang, mode string, content []string) {
	t.Helper()
	text := func(en, ru string) string {
		if lang == "ru" {
			return ru
		}
		return en
	}
	enabled := mode == "enabled"
	require := func(want string, shown bool) {
		t.Helper()
		if slices.Contains(content, want) != shown {
			t.Fatalf("%s expected %q visible=%v, got %v", page, want, shown, content)
		}
	}
	switch page {
	case "general":
		require(s.Project.Name, true)
		require(s.Project.Module, true)
	case "display":
		require(text("Width", "Ширина"), true)
		require("1280", true)
	case "quality":
		require(text("Render", "Отрисовка"), true)
	case "input":
		require(text("Input", "Ввод"), true)
		require(text("Input Focus", "Фокус ввода"), true)
	case "audio":
		require(text("Mixer routing", "Маршрутизация звука"), enabled)
		require(text("Enable a module that provides project settings for Audio.", "Для раздела «Звук» подключите модуль с настройками проекта."), !enabled)
	case "localization":
		require(text("Table", "Таблица"), true)
	case "accessibility":
		require(text("Reduce Motion", "Меньше движения"), enabled)
		require(text("UI Scale", "Масштаб интерфейса"), true)
	case "physics":
		require(text("Engine", "Движок"), true)
		require(text("Physics", "Физика"), enabled)
	case "nav":
		require(text("Navigation & AI", "Навигация и ИИ"), true)
	case "networking":
		require("Relay", enabled)
		require(text("Enable a networking extension to configure this section.", "Подключите сетевое расширение, чтобы настроить этот раздел."), !enabled)
	case "persistence":
		require(s.Project.Module, true)
		require(text("Saves", "Сохранения"), true)
	case "resources":
		require(text("References", "Ссылки"), true)
	case "export":
		require(text("Export", "Экспорт"), true)
	case "integrations":
		require(text("Agent", "Агент"), true)
		require("relay 1.0.0", enabled)
	case "diagnostics":
		require(text("Profiler", "Профилировщик"), true)
		require(text("Debug Draw", "Отладочная отрисовка"), enabled)
	default:
		t.Fatal(page)
	}
}
