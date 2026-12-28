package play

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/scene/sceneio"
)

func (c *Controller) tapeIdentity() ([32]byte, error) {
	var empty [32]byte
	ctx := c.ctx
	if ctx.Project == nil || ctx.Pipeline == nil || ctx.Engine == nil {
		return empty, errors.New("load a project before recording Play")
	}
	raw, err := ctx.Project.EncodeChecked()
	if err != nil {
		return empty, err
	}
	key := rewind.NewHasher()
	key.String(tapeMagic)
	key.String(engine.Version)
	key.Int(engine.StateHashVersion)
	key.Bytes(raw)
	cfg := ctx.Engine.TimeConfig()
	key.F64(cfg.FixedDelta)
	key.F64(cfg.MaxFrameDelta)
	key.Int(cfg.MaxFixedSteps)
	if ctx.Scripts != nil {
		host, ok := ctx.Scripts.(interface{ RecordingProgram() ([32]byte, error) })
		if !ok {
			return empty, errors.New("script host has no recording identity")
		}
		sum, err := host.RecordingProgram()
		if err != nil {
			return empty, err
		}
		key.Bytes(sum[:])
	}
	for _, a := range ctx.Pipeline.Assets() {
		if a.Error != "" {
			return empty, fmt.Errorf("resolve import errors in %s before using Play recordings", a.Path)
		}
		key.String(a.ID.String())
		key.String(a.Path)
		key.String(a.InputHash)
		key.String(a.Importer)
		key.Int(a.ImporterVersion)
	}
	return key.Sum(), nil
}

func (c *Controller) CanSaveTape() bool {
	h := c.hist
	return c.opening == nil && c.Held() && !c.advancing && !c.replaying && !c.ScriptStopped() && c.blocked == "" && h != nil && h.end < 0 && !c.beyond && !c.rebase && c.cursor > 0 && c.cursor == len(h.frames) && c.stepReq == stepNone && c.ctx.AssetRev == c.assetRev
}

func (c *Controller) SaveTape() ([]byte, error) {
	if !c.CanSaveTape() {
		return nil, errors.New("pause Play at the end of a complete recording")
	}
	project, err := c.tapeIdentity()
	if err != nil {
		return nil, err
	}
	h := c.hist
	assets := make([]ids.AssetID, len(h.scenes))
	for i, s := range h.scenes {
		id, ok := c.ctx.Pipeline.Lookup(s.name)
		d := c.ctx.Docs.Find(s.name)
		if !ok || id.IsZero() || d != nil && (d.Dirty() || sha256.Sum256(sceneio.Save(d.Scene())) != sha256.Sum256(s.data)) {
			return nil, fmt.Errorf("missing saved scene for Play at frame %d", h.firstFrame(i))
		}
		assets[i] = id
	}
	return h.encodeTape(project, c.StateHash(), assets, c.sections)
}

func (c *Controller) bindTape(h *recording, sources []tapeSource) error {
	docs := c.ctx.Docs
	prev := docs.Edit()
	if prev != nil {
		defer docs.SetActive(prev.ID)
	}
	type resolved struct {
		doc  *document.SceneDocument
		data []byte
		hash [32]byte
	}
	seen := make(map[ids.AssetID]resolved)
	for i, source := range sources {
		entry, ok := c.ctx.Pipeline.Entry(source.asset)
		if !ok || entry.Missing || entry.Error != "" || entry.Kind != asset.ArtScene || entry.Source == "" {
			return fmt.Errorf("missing Play scene at frame %d", h.firstFrame(i))
		}
		v, ok := seen[source.asset]
		if !ok {
			d, err := docs.Open(entry.Source)
			if err != nil {
				return err
			}
			if d.Dirty() {
				return fmt.Errorf("scene %s has unsaved changes", d.Path)
			}
			raw := sceneio.Save(d.Scene())
			v = resolved{d, raw, sha256.Sum256(raw)}
			seen[source.asset] = v
		}
		if v.hash != source.hash {
			return fmt.Errorf("changed Play scene %s at frame %d", entry.Source, h.firstFrame(i))
		}
		s := &h.scenes[i]
		s.doc, s.name, s.data = v.doc.ID, v.doc.Path, v.data
		if i == 0 {
			h.name, h.data = s.name, s.data
			h.bytes += len(s.data) + len(s.arrive.progress)
			h.sceneBytes += len(s.arrive.progress)
		} else {
			h.marks[i-1].From = sceneLabel(h.scenes[i-1].name)
			h.marks[i-1].To = sceneLabel(s.name)
			h.sceneBytes += s.cost()
			h.bytes += s.cost()
		}
		if h.bytes > h.limit {
			return errors.New("recording exceeds the Play history budget")
		}
	}
	return nil
}

// OpenTape verifies the project before entering Play and reconstructs the last scene from its arrival.
func (c *Controller) OpenTape(raw []byte) (err error) {
	if err := c.beginTape(raw); err != nil {
		return err
	}
	for c.opening != nil {
		if err := c.pumpTape(); err != nil {
			return err
		}
	}
	return nil
}

type tapeLoad struct {
	traceOffset int
	traceError  error
	start       int
	expected    [32]byte
	oldScale    float64
	assetRev    uint64
}

func (c *Controller) CanOpenTape() bool {
	return c.state == Stopped && !c.ScriptStopped() && c.blocked == "" && c.ctx.Project != nil
}

func (c *Controller) beginTape(raw []byte) error {
	if !c.CanOpenTape() {
		return errors.New("stop Play and the script debugger before opening a recording")
	}
	if c.beforeStart != nil {
		c.beforeStart()
	}
	if _, n := c.ctx.Problems.Blocking(); n > 0 {
		return errors.New("fix blocking problems before opening a recording")
	}
	identity, err := c.tapeIdentity()
	if err != nil {
		return err
	}
	h, sources, sum, err := decodeTape(raw, identity, c.limit)
	if err != nil {
		return fmt.Errorf("recording does not match this project or is damaged: %w", err)
	}
	if err = c.bindTape(h, sources); err != nil {
		return err
	}
	idx := len(h.scenes) - 1
	start := h.firstFrame(idx)
	next := h.scenes[idx]
	oldScale := c.scale
	if start < len(h.frames) {
		c.scale = h.frames[start].scale
	}
	c.hist = h
	if err = c.switchScene(next, c.ctx.Docs.Get(next.doc), true); err != nil {
		c.scale, c.hist = oldScale, nil
		return err
	}
	c.cursor, c.sceneIndex, c.beyond, c.rebase, c.stepReq = start, idx, false, false, stepNone
	c.playRevision++
	if c.keysOn() {
		c.capture(start)
	}
	c.opening = &tapeLoad{start: start, expected: sum, oldScale: oldScale, assetRev: c.ctx.AssetRev}
	if h.fixed != nil {
		c.opening.traceOffset = h.tickCount(start) * len(h.fixed.owners)
	}
	c.held = true
	c.state = Paused
	c.notify()
	return nil
}

// Limit the amount of work per editor frame. Replayed ticks always use the original deltas.
func (c *Controller) pumpTape() (err error) {
	job := c.opening
	defer func() {
		if err != nil {
			c.Stop()
		}
	}()
	h := c.hist
	if job.assetRev != c.ctx.AssetRev || h == nil || h.end >= 0 || c.rebase {
		return errors.New("inputs changed during Play replay")
	}
	until := time.Now().Add(4 * time.Millisecond)
	for i := 0; i < 12 && c.cursor < len(h.frames); i++ {
		if err = c.replay(c.cursor + 1); err != nil {
			return err
		}
		if job.traceError != nil {
			return job.traceError
		}
		if c.world.Time.Tick() != h.frames[c.cursor-1].tick {
			return fmt.Errorf("tick mismatch during Play at frame %d", c.cursor)
		}
		if time.Now().After(until) {
			break
		}
	}
	c.replayed = c.cursor - job.start
	if c.cursor < len(h.frames) {
		return nil
	}
	if h.fixed != nil && job.traceOffset != len(h.fixed.sums) {
		return errTape
	}
	c.pauseHere(false)
	sum := c.StateHash()
	diff := []string{}
	for i, v := range h.expected {
		if i >= len(c.sections) || c.sections[i] != v {
			diff = append(diff, v.Kind+" "+v.ID)
		}
	}
	if sum != job.expected || len(diff) > 0 || len(c.sections) != len(h.expected) {
		return fmt.Errorf("recording diverged after scene entry at frame %d (%s)", job.start, strings.Join(diff, ", "))
	}
	c.setReplaying(false)
	if err = c.resumeLoop(h.loopAt(c.cursor)); err != nil {
		return err
	}
	c.opening = nil
	c.notify()
	c.ctx.Notify(context.LevelInfo, i18n.Note("editor.play.reconstructed", "Play restored from scene entry at frame {first} through frame {last}", i18n.Int("first", int64(job.start)), i18n.Int("last", int64(c.cursor))))
	return nil
}
