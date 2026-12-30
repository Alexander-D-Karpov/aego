package play

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
)

// Play tapes rebuild a scene from its start. They never contain a cloned world or source code.
const (
	tapeMagic       = "AEPL\x01"
	tracedMagic     = "AEPL\x02"
	maxTapeBytes    = 32 << 20
	maxTapeFrames   = 36000
	maxTapeScenes   = 256
	maxTapeEvents   = 65536
	maxTapeControls = 4096
)

var errTape = errs.New(errs.FormatInvalid, "invalid or incomplete Play recording")

type tapeHead struct {
	Project                                            [32]byte
	State                                              [32]byte
	Frames, Inputs, Controls, Events, Scenes, Sections uint32
}

type tapeFrame struct {
	Loop                               persistence.LoopPosition
	Mono, Delta, Scale                 float64
	Tick                               uint64
	Control, Input, Break, ExternalEnd int32
	Paused, Step                       uint8
}

type tapeScene struct {
	Frame  uint32
	Asset  ids.AssetID
	Seed   uint64
	Source [32]byte
	Portal ids.NodeID
	Target ids.AssetID
	Loop   persistence.LoopPosition
}

type tapeWriter struct {
	bytes.Buffer
	err error
}

func (b *tapeWriter) put(v any) {
	if b.err != nil {
		return
	}
	if n := binary.Size(v); n < 0 || n > maxTapeBytes-b.Len()-sha256.Size {
		b.err = errTape
		return
	}
	b.err = binary.Write(&b.Buffer, binary.LittleEndian, v)
}
func (b *tapeWriter) text(s string, limit int) {
	if len(s) > limit || !utf8.ValidString(s) {
		b.err = errTape
		return
	}
	b.put(uint16(len(s)))
	b.put([]byte(s))
}

func flag(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}

func (h *recording) encodeTape(project, state [32]byte, assets []ids.AssetID, sections []engine.StateSection) ([]byte, error) {
	if len(sections) < 2 || len(sections) > 2048 || len(h.frames) == 0 || len(h.frames) > maxTapeFrames || len(h.scenes) == 0 || len(h.scenes) > maxTapeScenes || len(assets) != len(h.scenes) || len(h.hitstops) > maxTapeControls || len(h.externals) > maxTapeEvents || h.end >= 0 {
		return nil, errTape
	}
	var b tapeWriter
	if h.fixed != nil {
		b.WriteString(tracedMagic)
	} else {
		b.WriteString(tapeMagic)
	}
	b.put(tapeHead{project, state, uint32(len(h.frames)), uint32(len(h.inputs)), uint32(len(h.hitstops)), uint32(len(h.externals)), uint32(len(h.scenes)), uint32(len(sections))})
	for i, v := range sections {
		if !validSection(v, sections[:i]) {
			return nil, errTape
		}
		b.text(v.Kind, 16)
		b.text(v.ID, 256)
		b.put(flag(v.Covered))
		b.put(v.Sum)
	}
	for i, s := range h.scenes {
		if s.arrive.legacy != nil {
			return nil, fmt.Errorf("scene at frame %d requires a local callback", h.firstFrame(i))
		}
		a := s.arrive.record
		b.put(tapeScene{uint32(h.firstFrame(i)), assets[i], s.seed, sha256.Sum256(s.data), a.Portal, a.Target, s.arrive.loop})
		b.text(a.Instance, 1024)
		b.text(a.Spawn, 1024)
		b.text(a.Transition, 1024)
		b.text(a.Seats, 4096)
		if s.arrive.progressErr != nil {
			return nil, fmt.Errorf("frame %d: %w", h.firstFrame(i), s.arrive.progressErr)
		}
		b.put(uint32(len(s.arrive.progress)))
		b.put(s.arrive.progress)
	}
	for i := range h.inputs {
		r, err := h.inputs[i].Recording()
		if err != nil {
			return nil, fmt.Errorf("input %d: %w", i, err)
		}
		if _, err = r.Input(); err != nil {
			return nil, err
		}
		b.put(r)
		if b.err != nil {
			return nil, b.err
		}
	}
	for _, control := range h.hitstops {
		t := clock.NewTime(clock.Config{})
		t.RestoreHitstops(control.HitstopState, 0)
		t.RestorePauses(control.pauses)
		raw, err := t.SnapshotBytes()
		if err != nil {
			return nil, err
		}
		b.put(uint32(len(raw)))
		b.put(raw)
		if b.err != nil {
			return nil, b.err
		}
	}
	for _, e := range h.externals {
		b.text(e.Key, 192)
		b.put(e.Tick)
		b.put(e.Value)
		b.put(flag(e.Failed))
	}
	for _, f := range h.frames {
		b.put(tapeFrame{f.loop, f.mono, f.dt, f.scale, f.tick, f.hitstop, f.input, f.brk, f.externalEnd, flag(f.paused), f.step})
	}
	if h.fixed != nil {
		h.writeTrace(&b)
	}
	if b.err != nil {
		return nil, b.err
	}
	sum := sha256.Sum256(b.Bytes())
	b.Write(sum[:])
	return b.Bytes(), nil
}

type tapeReader struct {
	*bytes.Reader
	err error
}

func (r *tapeReader) get(v any) {
	if r.err == nil {
		r.err = binary.Read(r.Reader, binary.LittleEndian, v)
	}
}
func (r *tapeReader) data(n, limit int) []byte {
	if r.err != nil || n < 0 || n > limit || n > r.Len() {
		r.err = errTape
		return nil
	}
	b := make([]byte, n)
	_, r.err = io.ReadFull(r.Reader, b)
	return b
}
func (r *tapeReader) text(limit int) string {
	var n uint16
	r.get(&n)
	s := r.data(int(n), limit)
	if !utf8.Valid(s) {
		r.err = errTape
	}
	return string(s)
}

type tapeSource struct {
	asset ids.AssetID
	hash  [32]byte
}

func decodeTape(raw []byte, project [32]byte, limit int) (*recording, []tapeSource, [32]byte, error) {
	var zero [32]byte
	if len(raw) > maxTapeBytes || len(raw) < len(tapeMagic)+sha256.Size || !bytes.HasPrefix(raw, []byte("AEPL")) {
		return nil, nil, zero, errTape
	}
	if magic := string(raw[:len(tapeMagic)]); magic != tapeMagic && magic != tracedMagic {
		return nil, nil, zero, errs.New(errs.FormatVersion, "unsupported Play recording version")
	}
	end := len(raw) - sha256.Size
	if sha256.Sum256(raw[:end]) != [32]byte(raw[end:]) {
		return nil, nil, zero, errTape
	}
	r := tapeReader{Reader: bytes.NewReader(raw[len(tapeMagic):end])}
	var head tapeHead
	r.get(&head)
	if r.err != nil || head.Sections < 2 || head.Sections > 2048 || head.Project != project || project == zero || head.State == zero || head.Frames == 0 || head.Frames > maxTapeFrames || head.Inputs == 0 || head.Inputs > head.Frames || head.Controls > min(maxTapeControls, head.Frames) || head.Events > maxTapeEvents || head.Scenes < 1 || head.Scenes > min(maxTapeScenes, head.Frames+1) {
		return nil, nil, zero, errTape
	}
	h := newHistory(nil, "", limit)
	h.bytes = int(head.Frames)*frameSize + int(head.Inputs)*inputSize
	if h.bytes > h.limit || int(head.Frames)*binary.Size(tapeFrame{})+int(head.Inputs)*binary.Size(input.RecordedInput{}) > r.Len() {
		return nil, nil, zero, errTape
	}
	for range head.Sections {
		v := engine.StateSection{Kind: r.text(16), ID: r.text(256)}
		var covered uint8
		r.get(&covered)
		r.get(&v.Sum)
		v.Covered = covered == 1
		if covered > 1 || r.err != nil || !validSection(v, h.expected) || !v.Covered && v.Sum != zero {
			return nil, nil, zero, errTape
		}
		h.expected = append(h.expected, v)
	}
	var sources []tapeSource
	var previous uint32
	for i := range head.Scenes {
		var s tapeScene
		r.get(&s)
		a := persistence.PortalArrival{Target: s.Target, Portal: s.Portal, Instance: r.text(1024), Spawn: r.text(1024), Transition: r.text(1024), Seats: r.text(4096)}
		var size uint32
		r.get(&size)
		progress := r.data(int(size), persistence.MaxSceneProgress)
		if r.err != nil || !validLoop(s.Loop) || s.Asset.IsZero() || s.Seed == 0 || s.Source == zero || s.Frame > head.Frames || i == 0 && s.Frame != 0 || i != 0 && s.Frame <= previous || !s.Target.IsZero() && s.Target != s.Asset || s.Target.IsZero() && a != (persistence.PortalArrival{}) {
			return nil, nil, zero, errTape
		}
		if i != 0 {
			if s.Seed != portalSeed(h.scenes[i-1].seed, int(s.Frame), a) {
				return nil, nil, zero, errTape
			}
			h.marks = append(h.marks, SceneMark{Frame: int(s.Frame)})
		}
		previous = s.Frame
		sources = append(sources, tapeSource{s.Asset, s.Source})
		h.scenes = append(h.scenes, sceneStart{seed: s.Seed, arrive: arrival{record: a, progress: progress, loop: s.Loop}})
	}
	h.inputs = make([]input.State, head.Inputs)
	canonical := make([]byte, binary.Size(input.RecordedInput{}))
	for i := range h.inputs {
		var f input.RecordedInput
		offset := end - r.Len()
		r.get(&f)
		in, err := f.Input()
		if r.err != nil || err != nil || !canonicalInput(in, canonical, raw[offset:end-r.Len()]) {
			return nil, nil, zero, errTape
		}
		h.inputs[i] = in
	}
	for range head.Controls {
		var n uint32
		r.get(&n)
		b := r.data(int(n), 128<<10)
		t := clock.NewTime(clock.Config{})
		commit, err := t.PrepareRestore(b)
		if r.err != nil || err != nil {
			return nil, nil, zero, errTape
		}
		commit()
		ctl := controls{t.Hitstops(), t.Pauses()}
		h.hitBytes += hitSize + ctl.OwnerBytes()
		if h.hitBytes > h.limit-h.bytes {
			return nil, nil, zero, errTape
		}
		h.hitstops = append(h.hitstops, ctl)
	}
	h.bytes += h.hitBytes
	for range head.Events {
		e := engine.ExternalResult{Key: r.text(192)}
		r.get(&e.Tick)
		r.get(&e.Value)
		var failure uint8
		r.get(&failure)
		if r.err != nil || failure > 1 || e.Key == "" {
			return nil, nil, zero, errTape
		}
		e.Failed = failure == 1
		h.externalBytes += externalSize + len(e.Key)
		if h.externalBytes > h.limit-h.bytes {
			return nil, nil, zero, errTape
		}
		h.externals = append(h.externals, e)
	}
	h.bytes += h.externalBytes
	h.frames = make([]frameRec, head.Frames)
	prev := tapeFrame{Input: -1}
	for i := range h.frames {
		var f tapeFrame
		r.get(&f)
		if r.err != nil || i > 0 && h.sceneAt(i) == h.sceneAt(i-1) && f.Tick < prev.Tick || !validLoop(f.Loop) || !(f.Mono >= 0 && f.Delta >= 0 && f.Scale >= 0 && f.Scale <= clock.MaxScale) || math.IsInf(f.Mono+f.Delta, 0) || f.Paused > 1 || f.Step > stepFrame || f.Break < 0 ||
			f.Input < 0 || f.Input < prev.Input || f.Input > prev.Input+1 || uint32(f.Input) >= head.Inputs ||
			f.Control < prev.Control || f.Control > prev.Control+1 || uint32(f.Control) > head.Controls ||
			f.ExternalEnd < prev.ExternalEnd || f.ExternalEnd > prev.ExternalEnd+1024 || uint32(f.ExternalEnd) > head.Events {
			return nil, nil, zero, errTape
		}
		h.frames[i] = frameRec{loop: f.Loop, mono: f.Mono, dt: f.Delta, scale: f.Scale, tick: f.Tick, hitstop: f.Control, input: f.Input, brk: f.Break, externalEnd: f.ExternalEnd, paused: f.Paused == 1, step: f.Step}
		prev = f
	}
	if string(raw[:len(tapeMagic)]) == tracedMagic {
		if !h.readTrace(&r) {
			return nil, nil, zero, errTape
		}
	}
	if r.Len() != 0 || uint32(prev.Input+1) != head.Inputs || uint32(prev.Control) != head.Controls || uint32(prev.ExternalEnd) != head.Events {
		return nil, nil, zero, errTape
	}
	return h, sources, head.State, nil
}

func canonicalInput(in input.State, scratch, raw []byte) bool {
	v, err := in.Recording()
	if err != nil {
		return false
	}
	n, err := binary.Encode(scratch, binary.LittleEndian, v)
	return err == nil && bytes.Equal(scratch[:n], raw)
}

func validSection(v engine.StateSection, previous []engine.StateSection) bool {
	switch len(previous) {
	case 0:
		return v.Covered && v.Kind == "clock" && v.ID == ""
	case 1:
		return v.Covered && v.Kind == "rng" && v.ID == ""
	default:
		return v.Kind == "owner" && v.ID > previous[len(previous)-1].ID
	}
}
