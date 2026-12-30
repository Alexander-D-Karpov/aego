package play

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"os"
	"testing"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
)

func TestPlayTapeData(t *testing.T) {
	h := recorded(3)
	h.scenes = []sceneStart{{data: h.data, name: h.name, seed: 77}}
	loop := persistence.LoopPosition{Clip: ids.AssetID{Lo: 2}, Seconds: 0.125}
	h.frames[0].loop = loop
	h.inputs[0].ApplyKeyDown(input.KeyK, 0, input.ModCtrl, false)
	project, state := [32]byte{1}, [32]byte{2}
	raw, err := h.encodeTape(project, state, []ids.AssetID{{Hi: 1}}, []engine.StateSection{{Kind: "clock", Covered: true}, {Kind: "rng", Covered: true}})
	if err != nil {
		t.Fatal(err)
	}
	got, src, digest, err := decodeTape(raw, project, 0)
	if err != nil || digest != state || len(src) != 1 || src[0].hash != sha256.Sum256(h.data) || len(got.inputs) != 1 || len(got.frames) != 3 || got.loopAt(1) != loop || !got.inputs[0].KeyDown(input.KeyK) || got.inputs[0].KeyMods(input.KeyK) != input.ModCtrl {
		t.Fatal("lost state", err)
	}
	reject := func(buf []byte, key [32]byte, budget int) {
		t.Helper()
		if history, _, _, err := decodeTape(buf, key, budget); err == nil || history != nil {
			t.Fatal("unexpected partial history")
		}
	}
	reject(raw, state, 0)
	reject(raw, project, 1)
	reject(raw[:len(raw)-1], project, 0)
	broken := bytes.Clone(raw)
	broken[len(broken)-1] ^= 1
	reject(broken, project, 0)
	end := len(raw) - sha256.Size
	frame := end - binary.Size(tapeFrame{})
	var f tapeFrame
	if _, err := binary.Decode(raw[frame:end], binary.LittleEndian, &f); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*tapeFrame){
		"input":        func(v *tapeFrame) { v.Input = 9 },
		"negative":     func(v *tapeFrame) { v.Mono = -1 },
		"nan":          func(v *tapeFrame) { v.Delta = math.NaN() },
		"infinite":     func(v *tapeFrame) { v.Loop.Seconds = math.Inf(1) },
		"silentOffset": func(v *tapeFrame) { v.Loop.Seconds = 1 },
		"pause":        func(v *tapeFrame) { v.Paused = 2 },
		"events":       func(v *tapeFrame) { v.ExternalEnd = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			b := bytes.Clone(raw)
			v := f
			edit(&v)
			if _, err := binary.Encode(b[frame:end], binary.LittleEndian, v); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(b[:end])
			copy(b[end:], sum[:])
			if _, _, _, err := decodeTape(b, project, 0); err == nil {
				t.Fatal("accepted invalid frame")
			}
		})
	}
	inputOffset := end - len(h.frames)*binary.Size(tapeFrame{}) - binary.Size(input.RecordedInput{})
	for _, offset := range []int{len(tapeMagic) - 1, len(tapeMagic) + binary.Size(tapeHead{}) + 2, inputOffset + input.ScancodeCount + input.ButtonCount + 6*8} {
		b := bytes.Clone(raw)
		b[offset] = 2
		sum := sha256.Sum256(b[:end])
		copy(b[end:], sum[:])
		reject(b, project, 0)
	}
}

func TestPlayTapeAtSceneEntry(t *testing.T) {
	h := recorded(3)
	loop := persistence.LoopPosition{Clip: ids.AssetID{Hi: 1}, Seconds: 4.5}
	h.scenes = []sceneStart{{}, {arrive: arrival{loop: loop}}}
	h.marks = []SceneMark{{Frame: 2}}
	if h.loopAt(2) != loop || !h.loopAt(1).Clip.IsZero() || !h.loopAt(3).Clip.IsZero() {
		t.Fatal("wrong cursor at scene boundary")
	}
}

func TestPlayTapePositions(t *testing.T) {
	h := recorded(9)
	h.scenes = []sceneStart{{name: "a", seed: 21}, {name: "b", seed: 31}, {name: "a", seed: 41}}
	h.marks = []SceneMark{{Frame: 4}, {Frame: 7}}
	for i, tick := range []uint64{0, 2, 2, 3, 2, 3, 5, 1, 2} {
		h.frames[i].tick = tick
	}
	hits := h.positions("t2", 0, 1)
	if len(hits) != 3 || hits[0].Frame != 2 || hits[1].Frame != 5 || hits[2].Frame != 9 {
		t.Fatal(hits)
	}
	if hits := h.positions("t1", 0, 1); len(hits) != 1 || hits[0].Frame != 8 {
		t.Fatal("invented boundary", hits)
	}
	if hits := h.positions("#4", 0, 1); len(hits) != 1 || hits[0].Tick != 0 || hits[0].Seed != 31 {
		t.Fatal("arrival", hits)
	}
	h.cutAt(7, "edit")
	if hits := h.positions("t2", 3, 2); len(hits) != 2 || hits[0].Frame != 3 || hits[1].Frame != 5 {
		t.Fatal(hits)
	}
	for _, q := range []string{"-1", "8", "t-1", "t", "3.5", "#0", "t18446744073709551616"} {
		if rows := h.positions(q, 3, 2); len(rows) != 0 {
			t.Fatalf("invalid range %s: %v", q, rows)
		}
	}
}

func TestPlayTapeTransient(t *testing.T) {
	a, b := recorded(144), recorded(144)
	a.scenes = []sceneStart{{seed: 1}}
	b.scenes = []sceneStart{{seed: 1}}
	for i := range a.frames {
		a.frames[i].tick = uint64(i + 1)
		b.frames[i].tick = uint64(i + 1)
	}
	b.frames[136].scale = 0.5
	if n, why := compareJournal(a, b); n != 137 || why == "" {
		t.Fatal(n, why)
	}
	b.frames[136] = a.frames[136]
	if n, _ := compareJournal(a, b); n != -1 {
		t.Fatal(n)
	}
	b.frames[136].externalEnd = 1
	b.externals = []engine.ExternalResult{{Key: "test", Value: 1, Tick: 137}}
	if n, why := compareJournal(a, b); n != 137 || why == "" {
		t.Fatal(n, why)
	}
}

func TestPlayTapeFormats(t *testing.T) {
	raw, err := os.ReadFile("testdata/tape-v1.aepl")
	if err != nil {
		t.Fatal(err)
	}
	project := [32]byte{1}
	h, src, state, err := decodeTape(raw, project, 0)
	if err != nil || len(src) != 1 || h.fixed != nil || len(h.frames) != 3 || state != ([32]byte{2}) || h.scenes[0].seed != 77 {
		t.Fatal("legacy recording", err)
	}
	t.Log("format tape/legacy checked")
	h = recorded(1)
	h.scenes = []sceneStart{{data: h.data, name: h.name, seed: 77}}
	h.fixed = &tickTrace{}
	sections := []engine.StateSection{{Kind: "clock", Covered: true}, {Kind: "rng", Covered: true}}
	h.frames[0].tick = 1
	if err := h.appendTick(sections); err != nil {
		t.Fatal(err)
	}
	next, err := h.encodeTape(project, state, []ids.AssetID{{Hi: 1}}, sections)
	if err != nil || !bytes.HasPrefix(next, []byte(tracedMagic)) {
		t.Fatal("trace", err)
	}
	got, _, _, err := decodeTape(next, project, 0)
	if err != nil || !got.completeTrace() {
		t.Fatal("missing trace", err)
	}
	t.Log("format tape/current checked")
	for _, tc := range []struct {
		name string
		at   int
		code errs.Code
	}{
		{"unknown", 4, errs.FormatVersion}, {"damaged", len(next) - 1, errs.FormatInvalid},
	} {
		bad := bytes.Clone(next)
		bad[tc.at] ^= 128
		history, sections, state, err := decodeTape(bad, project, 0)
		if errs.CodeOf(err) != tc.code || history != nil || sections != nil || state != ([32]byte{}) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("format tape/%s checked", tc.name)
	}
}
