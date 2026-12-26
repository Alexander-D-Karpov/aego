package editor

import (
	"errors"
	"slices"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
)

type clipGesture struct {
	rev         uint64
	kind        string
	down        float32
	delta, base media.Tick
}

type copiedClip struct {
	lane   string
	clip   *aetext.Node
	window sequence.Window
}

func requireEditable(t *aetext.Node) error {
	if enabled(t, "locked") {
		return errors.New(i18n.Tr("editor.sequence.locked", "Track {track} is locked.", i18n.Str("track", attr(t))))
	}
	return nil
}

func shiftWindow(w sequence.Window, kind string, d media.Tick) (sequence.Window, error) {
	switch kind {
	case "move":
		return w.Move(d)
	case "slip":
		return w.Slip(d)
	case "left":
		t, err := w.Start.Add(d)
		if err != nil {
			return w, err
		}
		return w.Trim(t, w.End)
	case "right", "stretch":
		t, err := w.End.Add(d)
		if err != nil {
			return w, err
		}
		if kind == "stretch" {
			return w.Stretch(t)
		}
		return w.Trim(w.Start, t)
	}
	return w, sequence.ErrWindow
}

func (v *timeline) editClips(g clipGesture) error {
	if len(v.selected) == 0 || g.delta == 0 && g.kind != "split" && g.kind != "delete" {
		return nil
	}
	return v.write(g.rev, func(root *aetext.Node) error {
		count := 0
		for _, t := range root.Blocks {
			if t.Head != "track" {
				continue
			}
			clips := make([]*aetext.Node, 0, len(t.Blocks))
			for _, b := range t.Blocks {
				if !v.selected[attr(b)] {
					clips = append(clips, b)
					continue
				}
				if err := requireEditable(t); err != nil {
					return err
				}
				count++
				if g.kind == "delete" {
					continue
				}
				if g.kind == "split" {
					b2, err := sequence.SplitClip(b, g.base, fresh())
					if errors.Is(err, sequence.ErrFadeCut) {
						return errors.New(i18n.Tr("editor.sequence.split_fade", "Move the cut outside the fade."))
					}
					if err != nil {
						return err
					}
					clips = append(clips, b, b2)
					continue
				}
				c, err := sequence.ReadClip(b)
				if err != nil {
					return err
				}
				w, err := shiftWindow(c.Window, g.kind, g.delta)
				if err != nil {
					return err
				}
				sequence.WriteWindow(b, w)
				clips = append(clips, b)
			}
			t.Blocks = clips
		}
		if count != len(v.selected) {
			return sequence.ErrOutside
		}
		return nil
	})
}

func (v *timeline) copySelection() {
	v.copies = nil
	for _, t := range v.tracks {
		for i, c := range t.clips {
			if v.selected[c.ID] {
				v.copies = append(v.copies, copiedClip{attr(t.node), t.node.Blocks[i].Clone(), c.Window})
			}
		}
	}
}

func (v *timeline) paste(at media.Tick) error {
	if len(v.copies) == 0 {
		return nil
	}
	first := v.copies[0].window.Start
	for _, c := range v.copies {
		first = min(first, c.window.Start)
	}
	selected := map[string]bool{}
	focus := ""
	err := v.write(v.rev, func(root *aetext.Node) error {
		lanes := map[string]*aetext.Node{}
		for _, n := range root.Blocks {
			if n.Head == "track" {
				lanes[attr(n)] = n
			}
		}
		for _, c := range v.copies {
			t := lanes[c.lane]
			if t == nil {
				return sequence.ErrOutside
			}
			if err := requireEditable(t); err != nil {
				return err
			}
			w, err := c.window.Move(at - first)
			if err != nil {
				return err
			}
			b := c.clip.Clone()
			focus = fresh()
			selected[focus] = true
			b.Attrs = identity(focus)
			sequence.WriteWindow(b, w)
			t.Blocks = append(t.Blocks, b)
		}
		return nil
	})
	if err == nil {
		v.selected, v.focus = selected, focus
	}
	return err
}

func (v *timeline) modifyTrack(rev uint64, id, action string) error {
	return v.write(rev, func(root *aetext.Node) error {
		i := slices.IndexFunc(root.Blocks, func(n *aetext.Node) bool { return n.Head == "track" && attr(n) == id })
		if i < 0 {
			return sequence.ErrOutside
		}
		t := root.Blocks[i]
		if action != "locked" {
			if err := requireEditable(t); err != nil {
				return err
			}
		}
		switch action {
		case "locked", "muted":
			t.SetField(action, aetext.Bool(!enabled(t, action)))
		case "up", "down":
			step := 1
			if action == "up" {
				step = -1
			}
			for j := i + step; j >= 0 && j < len(root.Blocks); j += step {
				n := root.Blocks[j]
				if n.Head != "track" {
					continue
				}
				if err := requireEditable(n); err != nil {
					return err
				}
				root.Blocks[i], root.Blocks[j] = n, t
				return nil
			}
			return sequence.ErrOutside
		default:
			return sequence.ErrOutside
		}
		return nil
	})
}

func (v *timeline) snap(t, threshold media.Tick, drag bool) media.Tick {
	if v.grid == 3 {
		return t
	}
	rate := v.program.Rate()
	switch v.grid {
	case 1:
		rate = media.Rate{Num: v.bpm, Den: 60}
	case 2:
		rate = media.Rate{Num: 48000, Den: 1}
	}
	candidate := t
	distance := threshold
	if x, err := rate.Snap(t); err == nil && x >= 0 && x <= v.program.Duration() {
		candidate = x
	}
	near := func(x media.Tick) {
		d := x - t
		if d < 0 {
			d = -d
		}
		if d <= distance {
			candidate, distance = x, d
		}
	}
	near(0)
	near(v.program.Duration())
	if drag {
		near(v.cursor)
	}
	for _, l := range v.tracks {
		for _, c := range l.clips {
			if drag && v.selected[c.ID] {
				continue
			}
			near(c.Window.Start)
			near(c.Window.End)
		}
	}
	for _, m := range v.markers {
		near(tickOf(m, "at"))
	}
	return candidate
}
