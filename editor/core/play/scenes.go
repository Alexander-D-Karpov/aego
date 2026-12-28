package play

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"path"
	"sort"
	"strings"
	"unsafe"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene/sceneio"
)

// A scene starts with authored bytes, its own seed and the portal's immutable arrival data.
type sceneStart struct {
	data   []byte
	name   string
	seed   uint64
	doc    document.ID
	arrive arrival
}

type RecordedScene struct {
	Frame      int
	Name       string
	Seed       uint64 `json:",string"`
	SourceHash [32]byte
	Arrival    persistence.PortalArrival
}

// SceneHistory returns replay inputs without local devices, closures or editor document IDs.
func (c *Controller) SceneHistory() ([]RecordedScene, error) {
	h := c.hist
	if h == nil {
		return nil, errs.New(errs.EditorCommand, "no active recording")
	}
	out := make([]RecordedScene, len(h.scenes))
	for i, v := range h.scenes {
		frame := h.firstFrame(i)
		if v.arrive.legacy != nil {
			return nil, errs.New(errs.EditorCommand, fmt.Sprintf("scene transition at frame %d requires a local callback", frame))
		}
		out[i] = RecordedScene{Frame: frame, Name: v.name, Seed: v.seed, SourceHash: sha256.Sum256(v.data), Arrival: v.arrive.record}
	}
	return out, nil
}

func (s sceneStart) cost() int {
	return len(s.arrive.progress) + len(s.data) + len(s.name) + len(s.arrive.record.Seats) + len(s.arrive.record.Transition) + len(s.arrive.record.Spawn) + len(s.arrive.record.Instance) + int(unsafe.Sizeof(s)+unsafe.Sizeof(SceneMark{}))
}

func (h *recording) sceneAt(frame int) int {
	return sort.Search(len(h.marks), func(i int) bool { return h.marks[i].Frame > frame })
}

func (h *recording) firstFrame(i int) int {
	if i == 0 {
		return 0
	}
	return h.marks[i-1].Frame
}

func sceneLabel(name string) string {
	return strings.TrimSuffix(path.Base(name), path.Ext(name))
}

func (c *Controller) crossPortal(d *document.SceneDocument, arrive arrival) error {
	h := c.hist
	arrive.loop = c.loopPosition()
	next := sceneStart{sceneio.Save(d.Scene()), d.Path, portalSeed(c.seed, c.cursor, arrive.record), d.ID, arrive}
	held := c.held
	if err := c.switchScene(next, d, false); err != nil {
		return err
	}
	next.arrive.captureProgress(c.world)
	if c.cursor < len(h.frames) {
		h.truncate(c.cursor)
	}
	if c.cursor == 0 || next.cost() > h.limit-h.bytes {
		// The destination remains playable when the previous recording fills the budget.
		trace := h.fixed != nil
		h = newHistory(next.data, next.name, h.limit)
		if trace {
			h.fixed = &tickTrace{}
		}
		c.hist, c.cursor, c.sceneIndex = h, 0, 0
		h.scenes = []sceneStart{next}
		h.bytes += len(next.arrive.progress)
		h.sceneBytes += len(next.arrive.progress)
	} else {
		from := h.scenes[c.sceneIndex].name
		h.marks = append(h.marks, SceneMark{c.cursor, sceneLabel(from), sceneLabel(next.name)})
		h.scenes = append(h.scenes, next)
		h.sceneBytes += next.cost()
		h.bytes += next.cost()
		c.sceneIndex++
	}
	c.beyond, c.stepReq, c.rebase = false, stepNone, false
	if c.keysOn() {
		c.capture(c.cursor)
	}
	if held {
		c.Pause()
	} else {
		c.notify()
	}
	return nil
}

func (c *Controller) rebootAt(index int) error {
	h := c.hist
	s := h.scenes[index]
	d := c.ctx.Docs.Get(s.doc)
	if d == nil {
		var err error
		if d, err = c.ctx.Docs.Open(s.name); err != nil {
			return errs.Wrap(err, errs.EditorDocument, "cannot reopen recorded scene")
		}
		h.scenes[index].doc = d.ID
	}
	if music, ok := engine.ServiceOf[persistence.PortalMusic](c.world, persistence.PortalMusicID); ok {
		if resume := music.HoldPortalMusic(); resume != nil {
			defer func() { resume(c.world) }()
		}
	}
	if err := c.switchScene(s, d, true); err != nil {
		return err
	}
	c.sceneIndex, c.cursor, c.beyond = index, h.firstFrame(index), false
	if h.end == 0 {
		h.truncate(0)
		h.end, h.why = -1, ""
	}
	if c.keysOn() {
		c.capture(c.cursor)
	}
	return nil
}

func (c *Controller) switchScene(next sceneStart, real *document.SceneDocument, replay bool) error {
	oldWorld, oldScene, oldRunner := c.world, c.scene, c.runner
	oldSeed, oldInput, oldDetach, oldUnrec := c.seed, c.input, c.detach, c.unrec
	c.seed, c.detach, c.unrec = next.seed, nil, nil
	if err := c.start(next.data, next.name, replay, next.arrive); err != nil {
		if c.unrec != nil {
			c.unrec()
		}
		c.seed, c.input, c.detach, c.unrec = oldSeed, oldInput, oldDetach, oldUnrec
		c.world, c.scene, c.runner = oldWorld, oldScene, oldRunner
		return err
	}
	c.hist.testSource = false
	c.hist.actions = nil
	if oldUnrec != nil {
		oldUnrec()
	}
	if oldDetach != nil {
		oldDetach()
	}
	if next.arrive.legacy != nil {
		next.arrive.legacy(c.world)
	}
	proxy := real.PlayCopy(c.scene)
	if c.doc == real.ID {
		proxy.View = c.proxy.View
	}
	c.doc, c.proxy = real.ID, proxy
	c.ctx.Docs.SetActive(real.ID)
	c.ctx.Docs.SetPlay(proxy, c.world)
	c.watchEdits()
	c.assetRev = c.ctx.AssetRev
	c.bindKeys()
	c.spare, c.tspare = nil, nil
	return nil
}

// Local leases and legacy callbacks never enter the portable recording.
type arrival struct {
	record         persistence.PortalArrival
	progress       []byte
	progressErr    error
	loop           persistence.LoopPosition
	leases, legacy func(*engine.World)
}

func (a *arrival) captureProgress(w *engine.World) {
	if owner, ok := engine.ServiceOf[persistence.SceneProgress](w, persistence.ServiceID); ok {
		a.progress, a.progressErr = owner.SceneProgress()
	}
}

func (a arrival) present() bool { return a.legacy != nil || !a.record.Target.IsZero() }

func (a arrival) apply(w *engine.World) error {
	if a.record.Target.IsZero() {
		return nil
	}
	receiver, ok := engine.ServiceOf[persistence.ArrivalReceiver](w, persistence.ArrivalID)
	if !ok {
		return errs.New(errs.EditorCommand, "destination has no portal receiver")
	}
	if a.leases != nil {
		a.leases(w)
		a.record.Seats = ""
	}
	return receiver.Arrive(a.record)
}

// Derive a fresh scene stream without consuming the simulation RNG or sampling wall time.
func portalSeed(seed uint64, frame int, a persistence.PortalArrival) uint64 {
	b := []byte("aego.portal.v1")
	for _, v := range []uint64{seed, uint64(frame), a.Portal.Hi, a.Portal.Lo, a.Target.Hi, a.Target.Lo} {
		b = binary.LittleEndian.AppendUint64(b, v)
	}
	b = binary.LittleEndian.AppendUint64(b, uint64(len(a.Instance)))
	b = append(b, a.Instance...)
	b = append(b, a.Spawn...)
	sum := sha256.Sum256(b)
	return max(1, binary.LittleEndian.Uint64(sum[:]))
}
