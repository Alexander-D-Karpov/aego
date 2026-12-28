package play

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
)

func TestPlayTickTrace(t *testing.T) {
	sections := []engine.StateSection{{Kind: "clock", Covered: true}, {Kind: "rng", Covered: true}, {Kind: "owner", ID: "nohash"}}
	project, state := [32]byte{3}, [32]byte{4}
	h := recorded(4)
	h.scenes = []sceneStart{{seed: 8}}
	h.fixed = &tickTrace{}
	initial := h.bytes
	h.limit = h.bytes + 32
	if h.appendTick(sections) == nil || h.fixed.size() != 0 || h.bytes != initial {
		t.Fatal("partial trace escaped limit")
	}
	h.limit = DefaultHistoryLimit
	for i, tick := range []uint64{2, 2, 3, 4} {
		h.frames[i].tick = tick
		sections[1].Sum[0] = byte(i + 1)
		if err := h.appendTick(sections); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.appendTick(sections[:2]); err == nil || h.bytes != initial+h.fixed.size() {
		t.Fatal("ownership change")
	}
	assets := []ids.AssetID{{Lo: 1}}
	raw, err := h.encodeTape(project, state, assets, sections)
	if err != nil {
		t.Fatal(err)
	}
	got, _, _, err := decodeTape(raw, project, 0)
	if err != nil || !got.completeTrace() || got.fixed.row(2)[1].Sum[0] != 3 {
		t.Fatal("lost trace", err)
	}
	if _, _, _, err := decodeTape(raw, project, initial); err == nil {
		t.Fatal("decode exceeded budget")
	}
	job := new(tapeLoad)
	if err := job.verifyTick(got.fixed, 1, 1, got.fixed.row(0)); err != nil {
		t.Fatal(err)
	}
	if err := job.verifyTick(got.fixed, 1, 2, got.fixed.row(2)); err == nil {
		t.Fatal("tick mismatch went undetected")
	}
	ordinary := *got
	ordinary.fixed = nil
	cmp := context.PlayComparison{Frame: -1}
	compareTicks(&ordinary, h, &cmp, 1)
	if cmp.CheckedTicks != 0 || cmp.TickDifference != nil {
		t.Fatal("legacy recording invented a tick")
	}
	got.fixed.sums[7][0]++
	cmp.Frame = 3
	compareTicks(got, h, &cmp, 1)
	if cmp.CheckedTicks != 2 || cmp.TickDifference != nil {
		t.Fatal("looked past different input")
	}
	end := len(raw) - sha256.Size
	for _, mode := range []string{"short", "extra", "uncovered", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			body := bytes.Clone(raw[:end])
			switch mode {
			case "short":
				body = body[:end-1]
			case "extra":
				body = append(body, 0)
			case "uncovered":
				body[end-1] = 1
			case "overflow":
				i := end - 32*len(h.fixed.sums) - 2 - len("clock") - len("rng") - len("owner") - len("nohash") - 5*len(sections) - binary.Size(tapeFrame{})
				var f tapeFrame
				if _, err := binary.Decode(body[i:], binary.LittleEndian, &f); err != nil || f.Tick != 4 {
					t.Fatal(err, f.Tick)
				}
				f.Tick = math.MaxUint64
				if _, err := binary.Encode(body[i:], binary.LittleEndian, f); err != nil {
					t.Fatal(err)
				}
			}
			hash := sha256.Sum256(body)
			if _, _, _, err := decodeTape(append(body, hash[:]...), project, 0); err == nil {
				t.Fatal("accepted invalid trace")
			}
		})
	}
	got.truncate(2)
	if len(got.fixed.sums) != 6 || !got.completeTrace() {
		t.Fatal("trace not cut at branch")
	}
	h.marks = []SceneMark{{Frame: 2}}
	h.scenes = append(h.scenes, sceneStart{seed: 9})
	h.frames[2].tick = 1
	h.frames[3].tick = 2
	other := *h
	tr := *h.fixed
	tr.sums = append([][32]byte(nil), tr.sums...)
	tr.sums[7][0]++
	other.fixed = &tr
	cmp = context.PlayComparison{Frame: -1}
	compareTicks(h, &other, &cmp, 1)
	if cmp.TickDifference == nil || cmp.TickDifference.Tick != 1 || cmp.TickDifference.Frame != 3 || cmp.TickDifference.Visit != 2 {
		t.Fatal("wrong visit", cmp)
	}
}
