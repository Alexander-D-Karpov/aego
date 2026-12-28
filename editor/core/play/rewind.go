package play

import (
	"strconv"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
)

func (c *Controller) SetBlocked(why string) {
	c.blocked = why
}

func (c *Controller) SetHistoryLimit(bytes int) {
	c.limit = bytes
}

func (c *Controller) Taint(why string) {
	if c.hist == nil || c.replaying {
		return
	}
	if c.cursor == 0 {
		c.rebase = true
		return
	}
	c.hist.cutAt(c.cursor, why)
	c.dropKeys(c.cursor)
}

// Invalidate drops every recorded frame: a reboot would replay them with the changed code, assets or settings.
func (c *Controller) Invalidate(why string) {
	if c.hist == nil || c.replaying {
		return
	}
	c.hist.cutAt(0, why)
	c.dropKeys(-1)
}

func (c *Controller) Timeline() Timeline {
	tl := Timeline{Blocked: c.blocked}
	h := c.hist
	if h == nil || c.state == Stopped {
		return tl
	}
	if c.opening != nil {
		tl.Blocked = i18n.Tr("editor.play.reconstructing", "Replaying frame {at} of {total} · Stop to cancel", i18n.Int("at", int64(c.cursor)), i18n.Int("total", int64(len(h.frames))))
	}
	tl.Scenes = h.marks
	tl.Frames, tl.Cursor, tl.Usable, tl.Why, tl.Beyond = len(h.frames), c.cursor, h.usable(), h.why, c.beyond
	if c.cursor > 0 {
		tl.Tick = h.frames[c.cursor-1].tick
	}
	tl.Floor, tl.Keys, tl.KeyBytes, tl.KeysOff = c.floor, len(c.keys), c.keyBytes, c.kfOff
	tl.KeyTime, tl.KeyEvery = c.keyTime, c.every()
	tl.Cached, tl.CacheBytes, tl.Bytes = len(c.tkeys), c.tbytes, h.bytes
	if n := len(c.keys); n > 0 {
		tl.LastKey = c.keys[n-1].size
	}
	return tl
}

func (c *Controller) watchEdits() {
	if c.editUnsub != nil {
		c.editUnsub()
		c.editUnsub = nil
	}
	if c.proxy != nil {
		c.editUnsub = c.proxy.History.Subscribe(func() { c.Taint("the scene was edited during Play") })
	}
}

func (c *Controller) record(dt float64) bool {
	c.playRevision++
	h := c.hist
	if len(c.tkeys) > 0 {
		c.dropTransient(-1)
	}
	if c.cursor < len(h.frames) {
		h.truncate(c.cursor)
		c.dropKeys(c.cursor)
	}
	if rev := c.ctx.AssetRev; rev != c.assetRev {
		c.assetRev = rev
		h.cutAt(0, "assets were reloaded during Play")
		c.dropKeys(-1)
	}
	t := c.world.Time
	ok := h.add(dt, t, c.stepReq, &c.input)
	c.stepReq = stepNone
	c.cursor = len(h.frames)
	c.beyond = !ok
	return ok
}

func (c *Controller) Replayed() int {
	return c.replayed
}

func (c *Controller) CanSeekBack() bool {
	return c.opening == nil && !c.advancing && !c.ScriptStopped() && c.state != Stopped && c.hist != nil && c.blocked == "" && (c.cursor > c.floor || c.beyond)
}

func (c *Controller) StepBack() error {
	n := c.cursor - 1
	if c.beyond {
		n = c.hist.usable()
	}
	return c.Seek(n)
}

func (c *Controller) StepForward() error {
	if c.hist != nil && c.cursor < len(c.hist.frames) {
		return c.Seek(c.cursor + 1)
	}
	if c.state == Playing {
		c.Pause()
	}
	c.Step()
	return nil
}

func (c *Controller) Seek(n int) error {
	return c.seek(n, true)
}

// Scrub seeks without a notice, for dragging the timeline.
func (c *Controller) Scrub(n int) error {
	return c.seek(n, false)
}

func (c *Controller) seek(n int, notice bool) error {
	switch {
	case c.opening != nil:
		return errs.New(errs.EditorCommand, "wait for replay or stop Play")
	case c.ScriptStopped():
		return errs.New(errs.EditorCommand, "resume or stop the script before rewinding")
	case c.advancing || c.replaying:
		return errs.New(errs.EditorCommand, "wait for the current frame to finish before rewinding")
	case c.hist == nil || c.state == Stopped:
		return errs.New(errs.EditorCommand, "rewind works during Play")
	case c.blocked != "":
		return errs.New(errs.EditorCommand, c.blocked)
	}
	defer c.guard("rewind")
	c.applyRebase()
	n = min(max(n, c.floor), c.hist.usable())
	c.setReplaying(true)
	defer c.setReplaying(false)
	if err := c.rewindTo(n); err != nil {
		return err
	}
	err := c.replay(n)
	c.pauseHere(notice)
	if err != nil || !notice {
		return err
	}
	c.setReplaying(false)
	return c.FinishScrub()
}

func (c *Controller) rewindTo(n int) error {
	if i := c.hist.sceneAt(n); i != c.sceneIndex {
		return c.rebootAt(i)
	}
	if c.keysOn() {
		k := c.keyAt(max(n-1, 0))
		switch {
		case k == nil:
			return c.rebootAt(c.sceneIndex)
		case c.beyond || n < c.cursor || k.frame > c.cursor:
			c.restore(k)
		}
		return nil
	}
	if n < c.cursor || c.beyond {
		return c.rebootAt(c.sceneIndex)
	}
	return nil
}

func (c *Controller) replayCall() bool {
	c.rcalls++
	return c.rcalls == c.rbrk
}

// replay runs the recorded frames up to to, keeping transient keys near the target for scrubbing (D346).
func (c *Controller) replay(to int) error {
	h, w := c.hist, c.world
	brk := w.Break
	c.replaying = true
	c.replayed = max(to-c.cursor, 0)
	w.Break = c.replayFn
	defer func() { c.replaying = false; w.Break = brk }()
	for c.cursor < to {
		f := &h.frames[c.cursor]
		t := w.Time
		var hits controls
		if f.hitstop > 0 {
			hits = h.hitstops[f.hitstop-1]
		}
		t.RestoreHitstops(hits.HitstopState, f.mono)
		t.RestorePauses(hits.pauses)
		t.SetScale(f.scale)
		t.SetPaused(f.paused)
		switch f.step {
		case stepFixed:
			t.StepFixed()
		case stepFrame:
			t.StepFrame()
		}
		c.input = h.inputs[f.input]
		c.rcalls, c.rbrk = 0, f.brk
		w.BeginExternals(h.externals[h.externalEnd(c.cursor):f.externalEnd])
		c.advance(f.dt)
		if _, err := w.EndExternals(); err != nil {
			h.cutAt(c.cursor, err.Error())
			c.dropKeys(c.cursor)
			c.beyond = true
			return errs.Wrap(err, errs.EditorCommand, "recorded external results no longer match this frame")
		}
		c.cursor++
		if c.wantTransient(to) {
			c.keepTransient(to)
		}
	}
	return nil
}

func (c *Controller) pauseHere(notice bool) {
	t := c.world.Time
	c.scale = t.BaseScale()
	t.SetPaused(true)
	c.held = true
	c.stats.Frame, c.stats.Updates, c.stats.Tick, c.stats.Alpha = t.Frame(), t.Updates(), t.Tick(), t.Alpha()
	if c.state != Paused {
		c.state = Paused
		c.notify()
	}
	if notice {
		c.ctx.Notify(context.LevelInfo, i18n.Note("editor.play.rewound_to_tick_formatuint", "Rewound to tick {formatuint}", i18n.Str("formatuint", strconv.FormatUint(t.Tick(), 10))))
	}
}
