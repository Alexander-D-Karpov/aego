package gameui

import (
	"testing"

	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/engine"
)

type twoRegions struct{}

func (twoRegions) HasCaptions() bool { return true }
func (twoRegions) CurrentCaption(player int, top bool) (access.Caption, bool) {
	if player != 1 {
		return access.Caption{}, false
	}
	if top {
		return access.Caption{ID: "bell", Key: "station.go", Sound: true}, true
	}
	return access.Caption{ID: "mira", Key: "station.go", SpeakerKey: "station.go", Alignment: "end", Priority: 4}, true
}

func TestExternalCaptions(t *testing.T) {
	h, _, _ := controls(t, controlSource("button rect=[0,0,90,44]"))
	if h.world == nil {
		h.world = engine.NewWorld("receiver")
	}
	bilingual(t, h)
	h.world.SetView(access.DialogueCaptions, twoRegions{})
	h.EnableCaptions(false, true)
	if !h.hasCaptions() {
		t.Fatal("track not found")
	}
	if c, ok := h.ActiveCaption(1); ok {
		t.Fatal(c)
	}
	if c, ok := h.captionIn(1, true); !ok || !c.Sound || c.Text != "Launch" {
		t.Fatal(c)
	}
	if c, ok := h.ActiveCaption(0); ok {
		t.Fatal(c)
	}
	h.EnableCaptions(true, true)
	if err := h.SetLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	if c, ok := h.ActiveCaption(1); !ok || c.Style.Align != "end" || c.Text != "Старт — Старт" {
		t.Fatal(c)
	}
	if err := h.ShowCaption(Caption{ID: "interrupt", Player: 1, Key: "station.go", Priority: 5}); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.ActiveCaption(1); c.ID != "interrupt" {
		t.Fatal(c)
	}
	h.ClearCaption("interrupt")
	h.world.RemoveService(access.DialogueCaptions)
	if h.hasCaptions() {
		t.Fatal("detached captions stayed active")
	}
}
