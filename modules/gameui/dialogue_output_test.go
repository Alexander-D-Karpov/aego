package gameui

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/render/view"
)

func TestDialoguePresentationAcrossOutputs(t *testing.T) {
	h, _, s := controls(t, controlSource(
		`button rect=[40,96,136,40] text="Answer" action="accept" fill=#0a777aff`,
		`notice worldAnchor=true open=true tooltipDelay=6 text="Incoming" rect=[0,0,100,32] ink=#efdb99ff`,
		`label captionRegion=bottom rect=[0,160,400,80] text="Sample" fontSize=19 fill=#102030ff`,
	))
	h.world = engine.NewWorld("test")
	bilingual(t, h)
	h.EnableCaptions(true, true)
	h.SetReadability(1.25, 8)
	for seat := range 2 {
		h.SetOutput(seat, mathx.Rect{X: float32(seat) / 2, W: .5, H: 1})
	}
	screen, err := h.DialogueScreen(s.id, s.mounted, 0)
	if err != nil || screen != s.template {
		t.Fatal(screen, err)
	}
	if _, err = h.DialogueScreen(s.id, s.mounted, 1); err == nil || !strings.Contains(err.Error(), "player 0") {
		t.Fatal(err)
	}
	check := func(player int, expected string) {
		t.Helper()
		seen := 0
		for _, n := range h.Semantics(player) {
			if n.Role != "label" {
				continue
			}
			if n.Owner != player || n.Name != expected || expected == "" || len(n.Actions) != 0 {
				t.Fatalf("player %d caption %q, wanted %q", player, n.Name, expected)
			}
			seen++
		}
		if seen > 1 || (seen == 1) != (expected != "") {
			t.Fatalf("player %d got %d labels, wanted %q", player, seen, expected)
		}
	}
	check(0, "")
	if err := h.ShowCaption(Caption{Player: 0, ID: "signal", Key: "station.go"}); err != nil {
		t.Fatal(err)
	}
	for _, density := range []int{1, 2, 3, 1} {
		w, y := 800*density, 240*density
		h.BeginInput(inputactions.Surface{Density: float32(density), Width: w, Height: y, LogicalW: 800, LogicalH: 240, SafeInsets: [4]float32{13, 4, 19, 12}})
		left := view.View{Viewport: mathx.Rect{W: float32(w) / 2, H: float32(y)}, Camera: view.Camera2D{Zoom: float32(density)}}
		right := left
		right.Viewport.X = left.Viewport.W
		views := []view.View{left, right}
		h.scene.SetPosition(s.node, mathx.Vec2{X: -196})
		h.scene.UpdateTransforms()
		h.placeWorldNotices(views, func(i int) int32 { return int32(i) })
		els := h.Elements(s.node)
		if len(els) != 4 || els[1].Owner != 0 || !els[1].Interactive || els[1].Style.Fill != mathx.ColorRGB8(10, 119, 122) || els[1].Role != "button" {
			t.Fatal(els)
		}
		if pt, err := h.ClickPoint(s.address(1)); err != nil || pt != (mathx.Vec2{X: 129, Y: 128}) {
			t.Fatal(pt, err)
		}
		if n := els[2]; !n.Visible || n.Interactive || n.Clip.X != 21 || n.Clip.W != 100 || n.Style.Ink != mathx.ColorRGB8(239, 219, 153) {
			t.Fatal(n)
		}
		r, style, ok := h.captionPanel(0, 0, h.captionArea(0, w, y))
		if !ok || r != (mathx.Rect{X: 21, Y: 172, W: 371, H: 48}) || style.FontSize != 19 || style.Fill != mathx.ColorRGB8(16, 32, 48) {
			t.Fatal(density, r, style, ok)
		}
		for _, lang := range []string{"en", "ru"} {
			if err := h.SetLanguage(lang); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"en": "Launch", "ru": "Старт"}[lang]
			check(0, want)
			check(1, "")
			if info := h.Elements(s.node)[3]; !info.Visible || info.Text != want || info.Name != want || info.Interactive {
				t.Fatal(info)
			}
		}
	}
	if !h.ClearCaption("signal") {
		t.Fatal("missing cue")
	}
	check(0, "")
	if info := h.Elements(s.node)[3]; info.Visible || info.Text != "" || info.Name != "" {
		t.Fatal(info)
	}
}
