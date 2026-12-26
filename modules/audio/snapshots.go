package audio

import (
	"errors"
	"fmt"
	"math/bits"
	"slices"

	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

const maxSnapshots = 32

type Transition struct {
	Seconds float32
	Smooth  bool
}

type BusLevel struct {
	Bus  string
	Gain float32
}

type MixSnapshot struct {
	Name    string
	In, Out Transition
	Levels  []BusLevel
}

// SnapshotPreset returns independent settings that the caller may edit before applying.
func SnapshotPreset(id string) (MixSnapshot, bool) {
	v := MixSnapshot{Name: id, In: Transition{.12, true}, Out: Transition{.35, true}}
	switch id {
	case "conversation":
		v.Levels = []BusLevel{{"music", .45}, {"sfx", .72}}
	case "room":
		v.Levels = []BusLevel{{"ambience", .64}, {"sfx", .82}}
	case "pause":
		v.Levels = []BusLevel{{"music", .58}, {"sfx", .12}, {"ambience", .15}}
	default:
		return MixSnapshot{}, false
	}
	return v, true
}

type SnapshotHandle struct {
	module *Module
	serial uint64
}

type mixLayer struct {
	service     *Service
	owner       scene.NodeHandle
	id          SnapshotHandle
	priority    int
	name        string
	weight      float32
	enter, exit Transition
	mask        uint64
	gains       [mix.MaxBuses]float32
}

type snapshotState struct {
	serial  uint64
	layers  []mixLayer
	pending uint64
	targets [mix.MaxBuses]float32
	fades   [mix.MaxBuses]Transition
}

func transitionOK(v Transition) bool { return v.Seconds >= 0 && v.Seconds <= 60 }

func (m *Module) applyMix(service *Service, owner scene.NodeHandle, v MixSnapshot, priority int, weight float32) (SnapshotHandle, error) {
	if m == nil || m.mixer == nil || len(m.snapshots.layers) >= maxSnapshots || m.snapshots.serial == ^uint64(0) {
		return SnapshotHandle{}, errors.New("audio: mixer unavailable or snapshot capacity reached")
	}
	if len(v.Name) == 0 || len(v.Name) > 64 || !transitionOK(v.In) || !transitionOK(v.Out) || !(weight >= 0 && weight <= 1) || len(v.Levels) == 0 || len(v.Levels) > mix.MaxBuses {
		return SnapshotHandle{}, errors.New("audio: invalid snapshot name, weight, levels or transition")
	}
	if !owner.IsZero() && (service == nil || service.scene == nil || !service.scene.IsAlive(owner)) {
		return SnapshotHandle{}, errors.New("audio: missing snapshot owner")
	}
	layer := mixLayer{service: service, owner: owner, name: v.Name, weight: weight, priority: priority, enter: v.In, exit: v.Out}
	for _, p := range v.Levels {
		i, ok := m.mixer.Bus(p.Bus)
		bit := uint64(1) << i
		if !ok || layer.mask&bit != 0 || !(p.Gain >= 0 && p.Gain <= 4) {
			return SnapshotHandle{}, fmt.Errorf("audio: duplicate or invalid snapshot level on %q", p.Bus)
		}
		layer.mask |= bit
		layer.gains[i] = p.Gain
	}
	state := &m.snapshots
	state.serial++
	layer.id = SnapshotHandle{module: m, serial: state.serial}
	index := slices.IndexFunc(state.layers, func(other mixLayer) bool { return other.priority > priority })
	if index < 0 {
		index = len(state.layers)
	}
	state.layers = slices.Insert(state.layers, index, layer)
	m.blendSnapshots(layer.mask, layer.enter)
	return layer.id, nil
}

// ApplyMix releases the layer when its node or world goes away. A zero node binds to the world.
func (s *Service) ApplyMix(owner scene.NodeHandle, v MixSnapshot, priority int, weight float32) (SnapshotHandle, error) {
	if s == nil || s.world == nil || s.replaying() {
		return SnapshotHandle{}, errors.New("audio: no live world")
	}
	return s.m.applyMix(s, owner, v, priority, weight)
}

func (h SnapshotHandle) index() int {
	if h.module == nil || h.serial == 0 {
		return -1
	}
	return slices.IndexFunc(h.module.snapshots.layers, func(l mixLayer) bool { return l.id == h })
}
func (h SnapshotHandle) Active() bool { return h.index() >= 0 }

func (h SnapshotHandle) SetWeight(weight float32) bool {
	i := h.index()
	if i < 0 || !(weight >= 0 && weight <= 1) {
		return false
	}
	layer := &h.module.snapshots.layers[i]
	if layer.weight == weight {
		return true
	}
	fade := layer.enter
	if weight < layer.weight {
		fade = layer.exit
	}
	layer.weight = weight
	h.module.blendSnapshots(layer.mask, fade)
	return true
}

func (h SnapshotHandle) Release() bool {
	i := h.index()
	if i < 0 {
		return false
	}
	m := h.module
	layers := m.snapshots.layers
	mask, fade := layers[i].mask, layers[i].exit
	m.snapshots.layers = slices.Delete(layers, i, i+1)
	m.blendSnapshots(mask, fade)
	return true
}

func (s *Service) pruneMix(all bool) {
	if s.m == nil {
		return
	}
	for i := len(s.m.snapshots.layers) - 1; i >= 0; i-- {
		layer := &s.m.snapshots.layers[i]
		if layer.service == s && (all || !layer.owner.IsZero() && !s.scene.IsAlive(layer.owner)) {
			layer.id.Release()
		}
	}
}

// Higher priority blends last. At equal priority the most recent handle blends last.
func (m *Module) blendSnapshots(mask uint64, fade Transition) {
	st := &m.snapshots
	for ; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		g := float32(1)
		for j := range st.layers {
			layer := &st.layers[j]
			if layer.mask&(uint64(1)<<i) != 0 {
				g += (layer.gains[i] - g) * layer.weight
			}
		}
		st.targets[i], st.fades[i] = g, fade
		st.pending |= uint64(1) << i
	}
	m.flushMix()
}

func (m *Module) flushMix() {
	st := &m.snapshots
	for st.pending != 0 {
		i := bits.TrailingZeros64(st.pending)
		f := st.fades[i]
		if !m.mixer.Automate(i, st.targets[i], f.Seconds, f.Smooth) {
			return
		}
		st.pending &= st.pending - 1
	}
}

type MixContribution struct {
	Name         string
	Priority     int
	Weight, Gain float32
}

func (m *Module) EachContribution(bus int, fn func(MixContribution)) {
	if bus < 0 || bus >= mix.MaxBuses || fn == nil {
		return
	}
	for i := range m.snapshots.layers {
		layer := &m.snapshots.layers[i]
		if layer.mask&(uint64(1)<<bus) != 0 {
			fn(MixContribution{layer.name, layer.priority, layer.weight, layer.gains[bus]})
		}
	}
}

type mixID uint64

func (id mixID) in(s *Service) SnapshotHandle {
	if id == 0 || s == nil || s.m == nil || s.replaying() {
		return SnapshotHandle{}
	}
	h := SnapshotHandle{s.m, uint64(id)}
	if i := h.index(); i >= 0 && s.m.snapshots.layers[i].service == s {
		return h
	}
	return SnapshotHandle{}
}

func (m *Module) PreviewMix(v MixSnapshot, weight float32) (SnapshotHandle, error) {
	return m.applyMix(nil, scene.NodeHandle{}, v, 32768, weight)
}
