package gameui

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/gpu/null"
	"go.akarpov.ru/aego/render/text/shaped"
	"go.akarpov.ru/aego/scene"
)

type bindingGlyph string

func (g bindingGlyph) GlyphP(p int, action string) string {
	if p == 1 && action == "Talk" {
		return string(g)
	}
	return ""
}

func TestPreparedLinePauseClustersAndRewind(t *testing.T) {
	h, k, s := controls(t, controlSource(`label rect=[0,10,130,90] wrapText=true bindings=[{source=param path="line" target=text optional=true fallback="..."}]`))
	h.world = engine.NewWorld("line")
	root, _ := scene.Get[UIRoot](h.scene, s.node)
	root.Player = -1
	h.BeginInput(h.surface)
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}}}
	const key = "radio.hint"
	if err := table.Add("radio", "hint", "", "Á{@pause=100}{@pause=50}{@speed=20}{@em}中{@/em}{@instant}👩‍🚀文{@normal}!"); err != nil {
		t.Fatal(err)
	}
	if err := table.Add("radio", "talk", "", "عربي {@glyph=Talk}"); err != nil {
		t.Fatal(err)
	}
	prepared, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.useCatalog(i18n.NewGameCatalog(prepared), "en", locales.Pseudo{}); err != nil {
		t.Fatal(err)
	}
	ref := h.TextTarget(s.reference(0), "line")
	total, err := h.TypeLine(key, ref, nil, 10, 1)
	if err != nil || total != 400000 {
		t.Fatal(total, err)
	}
	h.flushModel(s)
	h.measure(s, 1, 130)
	w := &s.state[1]
	if !slices.Equal(w.reading.times, []int64{100000, 300000, 300000, 300000, 400000}) || !w.reading.highlighted(2, 3) || w.reading.highlighted(0, 2) || w.reading.highlighted(3, 9) {
		t.Fatal(w.reading)
	}
	orig := w.run
	for _, step := range []struct {
		at      int64
		visible string
	}{
		{0, ""}, {99999, ""}, {100000, "Á"}, {299999, "Á"}, {300000, "Á中👩‍🚀文"}, {400000, "Á中👩‍🚀文!"}, {200000, "Á"},
	} {
		if h.LineTime(ref, step.at) != (step.at >= total) {
			t.Fatal(step.at)
		}
		h.paint(k, s)
		if got := w.visibleBitmap(w.visibleLimit()); got != step.visible || w.run != orig {
			t.Fatalf("got %q at %d, expected %q", got, step.at, step.visible)
		}
	}
	s.root.Player = 0
	if _, err := h.TypeLine(key, ref, nil, 10, 1); err == nil {
		t.Fatal("another player's label")
	}
	s.root.Player = -1
	snap := h.Capture(nil)
	for _, glyph := range []bindingGlyph{"[Q]", "[Pad B]"} {
		h.world.SetView(inputactions.ReaderID, glyph)
		if total, err = h.TypeLine("radio.talk", ref, nil, 10, 1); err != nil || !strings.HasSuffix(w.reading.text, string(glyph)) {
			t.Fatal(total, err, w.reading)
		}
	}
	h.Restore(snap)
	h.AfterRestore()
	if !h.LineTime(ref, 400000) || h.LineTime(ref, 299999) || s.state[1].reveal != 2 {
		t.Fatal("lost schedule on rewind")
	}
	if total, err = h.TypeLine(key, ref, nil, 0, 1); err != nil || total != 0 || !h.LineTime(ref, 0) {
		t.Fatal(total, err)
	}
	for _, bad := range []int64{-1, 241} {
		if _, err = h.TypeLine(key, ref, nil, bad, 1); err == nil {
			t.Fatal("accepted rate", bad)
		}
	}
	if _, err = h.TypeLine(key, s.reference(0), nil, 5, 1); err == nil {
		t.Fatal("non-label")
	}
	if _, err = h.TypeLine("radio.bad", ref, nil, 5, 1); err == nil {
		t.Fatal("untranslated text")
	}
	if got := testing.AllocsPerRun(25, func() { h.LineTime(ref, 12) }); got != 0 {
		t.Fatal(got)
	}
	if !h.Reveal(ref, -1) || h.LineTime(ref, 0) || s.state[1].reading != nil {
		t.Fatal("manual reveal retained timing or emphasis")
	}
	if _, err := h.TypeLine(key, ref, nil, 10, 1); err != nil {
		t.Fatal(err)
	}
	if err := h.SetText(ref, "line", "replaced"); err != nil {
		t.Fatal(err)
	}
	h.flushModel(s)
	if s.state[1].reading != nil || h.LineTime(ref, 9999999) {
		t.Fatal("time from old line applied to new text")
	}
}

func TestMixedDialoguePaint(t *testing.T) {
	const greeting = "سَلَام 12 中文 東京 Á 👩‍🚀 "
	const name = "ليلى {@pause=8000}{@instant}{@give=key}"
	const want = greeting + "\u2068" + name + "\u2069!"
	h, k, s := controls(t, controlSource(`label rect=[0,0,320,224] wrapText=true bindings=[{source=param path="line" target=text optional=true fallback="..."}]`))
	h.world = engine.NewWorld("reading")
	src, _, _, id := stationFonts(t)
	src.testMount = *h.assets.(*testMount)
	h.assets = src
	table := &locales.Table{Version: 1, Default: "ar", Languages: []locales.Language{{Tag: "ar", Fonts: []string{id.String()}}}, Entries: []locales.Entry{{
		ID: "44444444444444445555555555555555", Domain: "radio", Name: "message",
		Params:       []locales.Param{{Name: "player", Type: locales.String}},
		Translations: map[string]locales.Translation{"ar": {State: locales.Ready, Revision: 1, Source: 1, Forms: map[string]string{locales.Other: greeting + "{player}!"}}},
	}}}
	prepared, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.useCatalog(i18n.NewGameCatalog(prepared), "ar", locales.Pseudo{}); err != nil {
		t.Fatal(err)
	}
	ref := h.TextTarget(s.reference(0), "line")
	total, err := h.TypeLine("radio.message", ref, locales.Args{"player": locales.Text(name)}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	h.flushModel(s)
	w := &s.state[1]
	bounds := shaped.Boundaries([]rune(want), nil)
	const step = 100000
	if w.reading.text != want || total != int64(len(bounds)-1)*step {
		t.Fatalf("player markup changed reading: %q, %d us", w.reading.text, total)
	}
	dev := null.New()
	prevLines := 0
	for _, width := range []float32{158, 320} {
		h.measure(s, 1, width)
		layout := w.layout
		if layout == nil || !w.run.RTL || w.run.Text != want || len(layout.Lines) < 2 || prevLines != 0 && len(layout.Lines) >= prevLines {
			t.Fatalf("unexpected wrapped shape for %.0f: %+v, %v", width, w.run, s.err)
		}
		prevLines = len(layout.Lines)
		glyphs, lines := slices.Clone(layout.Glyphs), slices.Clone(layout.Lines)
		last := 0
		for i, b := range bounds {
			if h.LineTime(ref, int64(i)*step) != (b == bounds[len(bounds)-1]) {
				t.Fatalf("completion at %d", i)
			}
			h.list.Reset()
			h.fonts.atlas.Begin(dev)
			calls := h.fonts.atlas.Hits + h.fonts.atlas.Misses
			h.paint(k, s)
			if s.err != nil || w.layout != layout || !slices.Equal(glyphs, w.layout.Glyphs) || !slices.Equal(lines, w.layout.Lines) {
				t.Fatalf("layout changed at step %d: %v", i, s.err)
			}
			limit := w.visibleLimit()
			if limit < 0 {
				limit = bounds[len(bounds)-1]
			}
			if limit < b || !slices.Contains(bounds, limit) {
				t.Fatal(i, limit)
			}
			shown := 0
			for _, g := range glyphs {
				if g.Start < limit && limit < g.End {
					t.Fatalf("split glyph at %d: %+v", limit, g)
				}
				if g.End <= limit {
					shown++
				}
			}
			if got := h.fonts.atlas.Hits + h.fonts.atlas.Misses - calls; got != uint64(shown) || shown < last {
				t.Fatalf("step %d sampled %d glyphs, want %d after %d", i, got, shown, last)
			}
			last = shown
		}
		if last == 0 || h.fonts.atlas.Uploads == 0 {
			t.Fatal("no glyphs were painted")
		}
	}
}
