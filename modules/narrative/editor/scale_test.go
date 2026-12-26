//go:build aego_story_profile

package editor

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func profileFrames(t *testing.T, name string, fn func(int)) {
	t.Helper()
	var before, after runtime.MemStats
	start := time.Now()
	fn(0)
	t.Logf("%s first_ns=%d", name, time.Since(start))
	for pass := 1; pass <= 3; pass++ {
		var ns [600]int64
		for i := range 120 {
			fn(i)
		}
		runtime.ReadMemStats(&before)
		for i := range ns {
			start = time.Now()
			fn(i + 120)
			ns[i] = time.Since(start).Nanoseconds()
		}
		runtime.ReadMemStats(&after)
		slices.Sort(ns[:])
		t.Logf("%s repeat=%d samples=600 p50_ns=%d p95_ns=%d p99_ns=%d max_ns=%d allocs=%d bytes=%d", name, pass, ns[299], ns[569], ns[593], ns[599], after.Mallocs-before.Mallocs, after.TotalAlloc-before.TotalAlloc)
	}
}

func longDialogue(t *testing.T) *graphView {
	t.Helper()
	var src strings.Builder
	src.WriteString(`dialogue version=1 {
    entry id="entrance" { name="start" next={id="enter" to="card1"} }
    `)
	edge := 0
	for i := 1; i <= 998; i++ {
		target := i + 1
		if i%16 == 0 {
			target = 999
		}
		fmt.Fprintf(&src, `choice id="card%d" {fallback={id="skip%d" to="card%d"} `, i, i, target)
		options := 2
		if i <= 5 {
			options++
		}
		for range options {
			edge++
			fmt.Fprintf(&src, `option id="opt%d" {text="crew.r%d" next={id="r%d" to="card%d"}} `, edge, edge, edge, i+1)
		}
		src.WriteString("}\n")
	}
	src.WriteString(`end id="card999" { result="sent" } }`)
	table := locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	for i := 1; i <= 10000; i++ {
		text := fmt.Sprintf("Signal %d", i)
		ru := fmt.Sprintf("Передача %d", i)
		if i == edge {
			ru = "Последняя сводка"
		}
		table.Entries = append(table.Entries, locales.Entry{ID: fmt.Sprintf("%032x", i), Domain: "crew", Name: fmt.Sprintf("r%d", i), Translations: map[string]locales.Translation{
			"en": {State: locales.Ready, Revision: 1, Source: 1, Forms: map[string]string{locales.Other: text}},
			"ru": {State: locales.Ready, Revision: 1, Source: 1, Forms: map[string]string{locales.Other: ru}},
		}})
	}
	b, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	ed := graphEditor(t, t.TempDir())
	req := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/crew.aedialogue", Kind: asset.ArtDialogue}
	if err := document.WriteAtomic(ed.Docs.Abs(req.Path), []byte(src.String())); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	doc, err := ed.Docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	v := &graphView{doc: doc, ed: ed, zoom: 1}
	v.refresh()
	if v.issue != nil {
		t.Fatal(v.issue)
	}
	t.Logf("graph cold_ns=%d nodes=%d edges=%d", time.Since(started), len(v.cards), len(v.spatial.edges))
	started = time.Now()
	v.lines.table, err = locales.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	v.lines.loaded = true
	t.Logf("locales cold_ns=%d rows=%d", time.Since(started), len(v.lines.table.Entries))
	if len(v.cards) != 1000 || len(v.spatial.edges) != 3000 || len(v.lines.table.Entries) != 10000 {
		t.Fatal("fixture size")
	}
	return v
}

func TestLargeDialogue(t *testing.T) {
	v := longDialogue(t)
	ui := core.New(text.NewFont(14, 1, 16, 13))
	state := new(input.State)
	r := mathx.Rect{W: 1280, H: 720}
	v.search = "СВОДКА"
	profileFrames(t, "localized-search", func(_ int) {
		v.selected = "entrance"
		v.findNext()
		if v.selected != "card998" {
			t.Fatalf("search %s %v", v.selected, v.editErr)
		}
	})
	profileFrames(t, "graph-pan", func(i int) {
		v.center = mathx.V2(440, float32(50*i))
		state.BeginFrame()
		ui.Begin(state, mathx.V2(r.W, r.H), 1)
		v.paint(ui, r)
		ui.End()
		if len(v.spatial.hits) > 200 {
			t.Fatal("offscreen content", len(v.spatial.hits))
		}
	})
	profileFrames(t, "lines-scroll", func(i int) {
		v.lines.scroll = float32(i * 45)
		state.BeginFrame()
		ui.Begin(state, mathx.V2(r.W, r.H), 1)
		v.drawLines(ui, r)
		ui.End()
	})
	var run *dialogue.Run
	profileFrames(t, "choice-step", func(i int) {
		var err error
		if i == 0 {
			run, err = v.graph.Start("start", 1, 1, 0)
			if err != nil {
				t.Fatal(err)
			}
		}
		option, ok := run.Offer(0)
		if !ok {
			t.Fatal("no active option")
		}
		if err = run.Choose(run.Ticket(), option.ID); err != nil || run.Done() {
			t.Fatal("choice", i, err)
		}
	})
	loop, err := dialogue.Parse([]byte(`dialogue version=1 {
        entry id="entry" {name="start" next={id="go" to="loop"}}
        branch id="loop" {if={visited="entry"} next={id="spin" to="loop"} otherwise={id="exit" to="done"}}
        end id="done" {result="ok"}
    }`), "cycle")
	if err != nil {
		t.Fatal(err)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	_, err = loop.Graph().Start("start", 1, 1, 0)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&b)
	t.Logf("loop duration_ns=%d bytes=%d err=%v", elapsed, b.TotalAlloc-a.TotalAlloc, err)
	if err == nil || !strings.Contains(err.Error(), "budget") || elapsed > time.Second || b.TotalAlloc-a.TotalAlloc > 8<<20 {
		t.Fatal("unbounded cycle", err)
	}
}

type cutFacts struct{ writes int }

func (s *cutFacts) Global(string) (aetext.Value, bool) { return aetext.Value{}, false }
func (s *cutFacts) ApplyFacts(batch []aetext.Field) error {
	if len(batch) != 2 || s.writes >= 3 || batch[0].Name != ([3]string{"sent1", "sent2", "sent3"})[s.writes] || !batch[0].Value.Bool || batch[1].Name == batch[0].Name || !batch[1].Value.Bool {
		return fmt.Errorf("unexpected marker or receipt %v", batch)
	}
	s.writes++
	return nil
}

func TestLongTimeline(t *testing.T) {
	const duration = 30 * 60 * media.Second
	var src strings.Builder
	fmt.Fprintf(&src, `sequence version=1 {duration=%d fps=60
        role id="lens" {kind="shot"}
        track id="shots" {kind="shot" role="lens" property="active"
    `, duration)
	for i := range media.Tick(10000) {
		fmt.Fprintf(&src, "clip id=\"c%d\" {start=%d end=%d}\n", i, i*duration/10000, (i+1)*duration/10000)
	}
	src.WriteString("}\n")
	for i := 1; i <= 3; i++ {
		fmt.Fprintf(&src, `marker id="m%d" {at=%d kind="set" target="sent%d" group="once%d" scope="attempt" value=true} `, i, duration*media.Tick(i)/4, i, i)
	}
	src.WriteString("}")
	source := src.String()
	start := time.Now()
	v := openTimeline(t, source)
	t.Logf("timeline cold_ns=%d clips=%d duration=%d", time.Since(start), len(v.locations), v.program.Duration())
	if len(v.locations) != 10000 || v.program.Duration() != duration || v.linkErr != nil {
		t.Fatal("timeline", v.linkErr)
	}
	var sampled []sequence.Sample
	profileFrames(t, "random-seek", func(i int) {
		at := media.Tick((i*7919+42)%108000) * media.Second / 60
		sampled = v.program.Evaluate(sampled, at)
		if len(sampled) != 1 || sampled[0].Source != at%(duration/10000) {
			t.Fatal("seek", at, sampled)
		}
	})
	id := sequence.Identity{Story: "signal", Quest: "station", Attempt: "first", Run: "intro"}
	var run *sequence.Run
	profileFrames(t, "sequential-step", func(i int) {
		var err error
		if i == 0 {
			run, err = v.program.New(id, 1, new(cutFacts))
			if err != nil {
				t.Fatal(err)
			}
		}
		result, err := run.Advance(media.Second / 60)
		if err != nil || result.More || result.Finished {
			t.Fatal("step", err)
		}
		sampled = v.program.Evaluate(sampled, run.Snapshot().Cursor)
		if len(sampled) != 1 {
			t.Fatal("play", i)
		}
	})
	profileFrames(t, "skip", func(_ int) {
		sink := new(cutFacts)
		run, err := v.program.New(id, 1, sink)
		if err != nil {
			t.Fatal(err)
		}
		result, err := run.Skip()
		if err != nil || result.More || !result.Finished || sink.writes != 3 {
			t.Fatal("skip", err, result, sink.writes)
		}
	})
	ui := core.New(text.NewFont(14, 1, 16, 13))
	frame := &services.Frame{UI: ui, Focused: true}
	state := new(input.State)
	v.span = 5 * media.Second
	profileFrames(t, "timeline-pan", func(i int) {
		v.offset = media.Tick((i*7919+42)%1795) * media.Second
		state.BeginFrame()
		ui.Begin(state, mathx.V2(1280, 720), 1)
		v.lanes(frame, mathx.Rect{W: 1280, H: 720})
		ui.End()
		if len(v.visible) > 30 || len(v.visible) < 27 {
			t.Fatal("visible", len(v.visible))
		}
	})
}
