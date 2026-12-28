//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/docs"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
	"go.akarpov.ru/aego/ui/theme"
)

func TestDeveloperGuidesNative(t *testing.T) {
	editorProfiles(t, testGuideSearch)
}

func testGuideSearch(t *testing.T, lang string, palette theme.Mode, density float32, name string) {
	s := openCodeProfile(t, lang, palette, density)
	ws := s.App.Workspace()
	ui := s.App.Context().UI
	if i18n.Default().Language() != lang || !ui.Icons.Has("help.book") {
		t.Fatal("language or guide icon", lang)
	}
	panel, ok := ws.Panel(docs.ID)
	if !ok {
		t.Fatal("missing help")
	}
	help := panel.(*docs.Panel)
	items := help.Guides()
	if lang == "ru" {
		found := false
		for _, group := range s.Host.Docs.GroupNavigation() {
			if group.ID == "editor" && group.Titles[lang] == "Редактор" {
				found = true
			}
		}
		if !found {
			t.Fatal("missing translated navigation")
		}
	}
	if len(items) != 11 {
		t.Fatal("missing guides", items)
	}
	screenshot := func(suffix string) {
		if dir := os.Getenv("AEGO_SCRIPT_SHOTS"); dir != "" {
			interopShot(t, s, filepath.Join(dir, name+"-"+suffix+".png"))
		}
	}
	for _, control := range []string{"keyboard", "mouse"} {
		for _, item := range items {
			want := strings.TrimPrefix(item.Loc.Ref, "ref:")
			for _, down := range []bool{true, false} {
				if !sdl.TestEditKey(input.KeyP, down, down, down) {
					t.Fatalf("%s %s: %s", control, want, "search shortcut")
				}
				interopStep(t, s)
			}
			if !ui.ModalActive() {
				t.Fatalf("%s %s: search did not open", control, want)
			}
			query := "?" + strings.ToLower(item.Label)
			if want == context.GuideReplay {
				query = strings.ToLower(item.Label)
			}
			if !sdl.TestTextInput(query) {
				t.Fatalf("%s %s: %s", control, want, "text input")
			}
			for range 2 {
				interopStep(t, s)
			}
			if want == context.GuideReplay && control == "keyboard" {
				screenshot("search")
			}
			if control == "keyboard" {
				interopKey(t, s, input.KeyF1, false)
			} else {
				th := ui.Theme
				y := max(float32(20), ui.Size().Y*0.12) + th.Padding + 2*(th.RowHeight+th.Spacing) + (th.RowHeight+2)/2
				interopClick(t, s, ui.Size().X/2, y)
			}
			interopStep(t, s)
			_, visible := ws.Tree.PanelRect(docs.ID)
			if ui.ModalActive() || !visible || help.Address() != want {
				t.Fatalf("query %q, modal %t, visible %t, address %q", query, ui.ModalActive(), visible, help.Address())
			}
			if want == context.GuideReplay && control == "keyboard" {
				screenshot("guide")
			}
			t.Logf("guide %s %s %s opened", name, control, want)
		}
	}
}
