//go:build aego_gltest && linux && cgo && !aego_nonative

package integration

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/iconuse"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/ui/theme"
)

func TestGameUIIconsGL(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := project.Load(copyExample(t, "ui-coop"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(p, edit.Config{Hidden: true, Width: 1560, Height: 1040, NoWatch: true, Recent: filepath.Join(t.TempDir(), "recent"), Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	if _, err := ctx.Docs.Open("scenes/main.aescene"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	sc := ctx.Scene()
	h := sc.Find(sc.Root(), "Camera")
	if h.IsZero() {
		t.Fatal("missing camera")
	}
	icons := ctx.UI.Icons
	for _, k := range uidoc.Palette() {
		if !icons.Has(iconuse.Control(k.Name)) {
			t.Errorf("missing icon for %s", k.Name)
		}
	}
	capture := func(file string) {
		t.Helper()
		s.Step()
		if dir := os.Getenv("AEGO_SCREEN_ICON_SHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			var shot *image.RGBA
			s.Engine.CaptureFrame(func(im *image.RGBA, err error) {
				if err != nil {
					t.Error(err)
				}
				shot = im
			})
			s.Step()
			if shot == nil {
				t.Fatal("empty frame")
			}
			f, err := os.OpenFile(filepath.Join(dir, file+".png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, shot); err != nil {
				t.Fatal(err)
			}
		}
	}
	themes := []struct {
		name string
		mode theme.Mode
	}{{"dark", theme.ModeDark}, {"light", theme.ModeLight}}
	for _, style := range themes {
		s.App.SetThemeMode(style.mode)
		s.Step()
		add := s.App.AddPalette()
		add.AddComponent([]ids.NodeID{sc.ID(h)}, nil)
		pal := add.Palette()
		checkIcons := func(mode string) {
			t.Helper()
			if len(pal.Items()) == 0 {
				t.Fatalf("%s palette empty", mode)
			}
			for _, item := range pal.Items() {
				if item.Icon == "" || !icons.Has(item.Icon) {
					t.Errorf("%s %s: missing icon %q", mode, item.Key, item.Icon)
				}
				if icon := pal.CategoryIcon(item.Category); icon == "" || !icons.Has(icon) {
					t.Errorf("%s %s: missing category icon %q for %q", mode, item.Key, icon, item.Category)
				}
			}
		}
		checkIcons("components")
		pal.Open["Game UI"] = true
		pal.SetQuery("")
		capture("categories-" + style.name)
		pal.SetQuery("UI Root")
		capture("add-" + style.name)
		found := false
		for _, item := range pal.Items() {
			if item.Key != "comp:gameui.UIRoot" {
				continue
			}
			found = true
			category := pal.CategoryIcon(item.Category)
			if category != "cat.gameui" || item.Icon != "gameui.root" || !icons.Has(category) || !icons.Has(item.Icon) {
				t.Fatalf("palette=%+v category=%q", item, category)
			}
		}
		if !found || !add.Active() {
			t.Fatal("UI Root missing from Add Component")
		}
		add.Close()
		add.CreateNode(sc.ID(h), templates.Place{}, nil, nil)
		checkIcons("create")
		add.Close()
	}
	if _, err := ctx.OpenAssetPath("assets/console.aeui"); err != nil {
		t.Fatal(err)
	}
	for _, style := range themes {
		s.App.SetThemeMode(style.mode)
		s.Step()
		capture("screen-" + style.name)
	}
}
