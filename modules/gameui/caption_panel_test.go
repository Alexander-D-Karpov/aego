package gameui

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

func TestCaptionPanelUsesPlayerAreaAndPreferences(t *testing.T) {
	h, _, s := controls(t, controlSource(`label captionRegion=bottom rect=[24,170,352,60] fontSize=18 fill=#102030ff ink=#ffd8aaff text="Sample"`))
	h.world = engine.NewWorld("scene")
	bilingual(t, h)
	h.EnableCaptions(true, true)
	if h.Elements(s.node)[1].Visible {
		t.Fatal("sample text leaked into play")
	}
	if err := h.ShowCaption(Caption{ID: "one", Key: "station.go", Player: 0}); err != nil {
		t.Fatal(err)
	}
	panel := h.Elements(s.node)[1]
	if !panel.Visible || panel.Text != "Launch" || panel.Interactive {
		t.Fatal(panel)
	}
	area := mathx.Rect{X: 30, Y: 8, W: 286, H: 216}
	r, st, ok := h.captionPanel(0, 0, area)
	if !ok || r != (mathx.Rect{X: 30, Y: 170, W: 286, H: 54}) {
		t.Fatal(r, ok)
	}
	theme := h.captionTheme(st, defaultCaptionStyle())
	if theme.Size != 18 || theme.Ink != mathx.ColorRGB8(255, 216, 170) || theme.Background != mathx.ColorRGB8(16, 32, 48) {
		t.Fatal(theme)
	}
	h.SetHighContrast(true)
	contrast := h.captionTheme(st, CaptionStyle{Ink: mathx.White, Background: mathx.Gray(0)})
	if contrast.Ink != mathx.White || contrast.Background != mathx.Gray(0) {
		t.Fatal(contrast)
	}
	for _, p := range []int{-1, 2} {
		if _, _, ok := h.captionPanel(p, 0, area); ok {
			t.Fatal("wrong output", p)
		}
	}
	if _, _, ok := h.captionPanel(0, 1, area); ok {
		t.Fatal("wrong region")
	}
	root, _ := scene.Get[UIRoot](h.scene, s.node)
	root.Visible = false
	h.BeginInput(h.surface)
	if alternative, _, used := h.captionPanel(0, 0, area); used || alternative != area {
		t.Fatal("fallback", alternative, used)
	}
	if _, err := uidoc.Parse([]byte(controlSource(`button captionRegion=bottom`)), "invalid"); err == nil {
		t.Fatal("button accepted")
	}
}
