package editor

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type keyGraph struct {
	rev        uint64
	lane, clip string
	original   map[float32]media.Tick
	curve      curve.Curve
	state      *widgets.CurveState
	edited     bool
}

func (v *timeline) openKeys() error {
	lane, c := v.clip(v.focus)
	if c == nil || len(c.Keys) == 0 {
		return sequence.ErrOutside
	}
	if err := requireEditable(lane.node); err != nil {
		return err
	}
	g := &keyGraph{rev: v.rev, lane: attr(lane.node), clip: c.ID, state: widgets.NewCurveState(), original: map[float32]media.Tick{}}
	for _, k := range c.Keys {
		t := float32(float64(k.At) / float64(media.Second))
		if _, dup := g.original[t]; dup {
			return errors.New(i18n.Tr("editor.sequence.close_keys", "Use exact tick input to edit these closely spaced keys."))
		}
		g.original[t] = k.At
		pt := curve.Key{T: t, V: k.Value, In: k.In, Out: k.Out, Tangent: k.Tangent}
		switch {
		case k.Bezier:
			pt.Interp = curve.InterpBezier
		case k.Ease == curve.None:
			pt.Interp = curve.InterpStep
		case k.Ease == curve.Linear:
			pt.Interp = curve.InterpLinear
		default:
			return errors.New(i18n.Tr("editor.sequence.easing_keys", "Edit easing presets in Key. The graph supports Step, Linear and Bezier."))
		}
		g.curve.Keys = append(g.curve.Keys, pt)
	}
	slices.SortFunc(g.curve.Keys, func(a, b curve.Key) int { return cmp.Compare(a.T, b.T) })
	v.curve = g
	return nil
}

func (v *timeline) saveKeys(g *keyGraph) error {
	return v.write(g.rev, func(root *aetext.Node) error {
		lane := findTimelineNode(root, g.lane)
		if err := requireEditable(lane); err != nil {
			return err
		}
		clip := findTimelineNode(lane, g.clip)
		if clip == nil || len(g.curve.Keys) == 0 || len(g.curve.Keys) > sequence.MaxKeys {
			return sequence.ErrOutside
		}
		clip.Blocks = nil
		for _, pt := range g.curve.Keys {
			at, ok := g.original[pt.T]
			if !ok {
				ticks := math.Round(float64(pt.T) * float64(media.Second))
				if !(ticks >= 0 && ticks < math.MaxInt64) {
					return sequence.ErrOutside
				}
				at = media.Tick(ticks)
			}
			key := sequence.Key{At: at, Value: pt.V, Ease: curve.Linear, In: pt.In, Out: pt.Out, Tangent: pt.Tangent, Bezier: pt.Interp == curve.InterpBezier}
			if pt.Interp == curve.InterpStep {
				key.Ease = curve.None
			}
			clip.Blocks = append(clip.Blocks, sequence.KeyNode(key))
		}
		return nil
	})
}

func (v *timeline) drawKeys(ui *core.Context, area mathx.Rect) {
	g := v.curve
	if ui.KeyPressed(input.KeyEscape) || v.ed.Docs.InPlay() || !v.doc.Binding.PreviewCurrent(g.rev) || g.clip != v.focus {
		if g.state.Dragging() {
			ui.ReleaseMouse()
		}
		v.curve = nil
		return
	}
	r := area
	r.H = ui.Theme.RowHeight
	if timelineButton(ui, r, 0, 5, "leaveKeys", i18n.Tr("editor.sequence.tracks", "Tracks")) {
		v.curve = nil
		return
	}
	k := g.state.Key
	if k >= 0 && k < len(g.curve.Keys) {
		pt := &g.curve.Keys[k]
		mode := int(pt.Interp)
		if widgets.Combo(ui, ui.ID("seq.interp"), cell(r, 1, 5), &mode, []string{i18n.Tr("editor.widgets.curve.bezier", "Bezier"), i18n.Tr("editor.widgets.curve.linear", "Linear"), i18n.Tr("editor.widgets.curve.step", "Step")}, false) {
			pt.Interp = curve.Interp(mode)
			g.curve.Smooth()
			v.editErr = v.saveKeys(g)
			v.curve = nil
			return
		}
		tg := int(pt.Tangent)
		if widgets.Combo(ui, ui.ID("seq.tangent"), cell(r, 2, 5), &tg, []string{i18n.Tr("editor.widgets.curve.auto", "Auto"), i18n.Tr("editor.widgets.curve.linear", "Linear"), i18n.Tr("editor.widgets.curve.free", "Free")}, false) {
			pt.Tangent = curve.Tangent(tg)
			g.curve.Smooth()
			v.editErr = v.saveKeys(g)
			v.curve = nil
			return
		}
		box := cell(r, 3, 5)
		box.W = r.X + r.W - box.X
		status := fmt.Sprintf("%.4g s   %.4g   ↗ %.4g   ↘ %.4g", pt.T, pt.V, pt.In, pt.Out)
		ui.TextIn(box, widgets.Elide(ui, status, box.W), ui.Theme.Text, core.AlignLeft)
	}
	area.Y += r.H + 4
	area.H -= r.H + 4
	if area.H < 32 {
		return
	}
	wasDragging := g.state.Dragging()
	edit := widgets.CurveGraph(ui, ui.ID("seq.keys"), area, &g.curve, g.state)
	g.edited = g.edited || edit.Changed
	if edit.End && g.edited {
		if !wasDragging || ui.MouseReleased(input.MouseLeft) {
			v.editErr = v.saveKeys(g)
		}
		v.curve = nil
	}
}
