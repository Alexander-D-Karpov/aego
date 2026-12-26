package play

import (
	"path"
	"sort"
	"strings"
	"time"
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
	arrive func(*engine.World)
}

func (s sceneStart) cost() int {
	return len(s.data) + len(s.name) + int(unsafe.Sizeof(s)+unsafe.Sizeof(SceneMark{}))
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

func (c *Controller) crossPortal(d *document.SceneDocument, arrive func(*engine.World)) error {
	h := c.hist
	next := sceneStart{sceneio.Save(d.Scene()), d.Path, uint64(time.Now().UnixNano()) | 1, d.ID, arrive}
	held := c.held
	if err := c.switchScene(next, d, false); err != nil {
		return err
	}
	if c.cursor < len(h.frames) {
		h.truncate(c.cursor)
	}
	if c.cursor == 0 || next.cost() > h.limit-h.bytes {
		// The destination remains playable when the previous recording fills the budget.
		h = newHistory(next.data, next.name, h.limit)
		c.hist, c.cursor, c.sceneIndex = h, 0, 0
		h.scenes = []sceneStart{next}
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
	if err := c.start(next.data, next.name); err != nil {
		if c.unrec != nil {
			c.unrec()
		}
		c.seed, c.input, c.detach, c.unrec = oldSeed, oldInput, oldDetach, oldUnrec
		c.world, c.scene, c.runner = oldWorld, oldScene, oldRunner
		return err
	}
	if oldUnrec != nil {
		oldUnrec()
	}
	if oldDetach != nil {
		oldDetach()
	}
	c.setReplaying(replay)
	if next.arrive != nil {
		next.arrive(c.world)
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
