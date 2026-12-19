package gameui

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math"
	"strings"

	"aego/core/ids"
	"aego/core/mathx"
	"aego/engine/res"
	"aego/format/uidoc"
	"aego/gpu"
	"aego/render/text"
	"aego/render/text/shaped"
	"aego/ui/draw"
)

const baked = "fonts/ui-16@2"

type fontSource interface {
	FontData(ids.AssetID) ([]byte, bool)
}

type loadedFace struct {
	face     *shaped.Face
	revision uint32
	hash     [32]byte
	bytes    int
}
type fontStore struct {
	device          gpu.Device
	linear, nearest gpu.SamplerHandle
	baked           *text.Font
	faces           map[ids.AssetID]loadedFace
	shaper          shaped.Shaper
	atlas           shaped.Atlas
	bytes           int
}

func (f *fontStore) close() {
	f.atlas.Close()
	if f.device != nil && f.baked != nil && !f.baked.Texture.IsZero() {
		f.device.DestroyTexture(f.baked.Texture)
	}
	*f = fontStore{}
}

func (f *fontStore) metrics() *text.Font {
	if f.baked == nil {
		data, _ := fs.ReadFile(res.FS(), baked+".json")
		f.baked, _ = text.BakedMetrics(data)
	}
	return f.baked
}

func (f *fontStore) load(src fontSource, id ids.AssetID, rev uint32) (*shaped.Face, error) {
	old, ok := f.faces[id]
	if ok && old.revision == rev {
		return old.face, nil
	}
	if src == nil {
		return nil, fmt.Errorf("no prepared fonts")
	}
	data, found := src.FontData(id)
	if !found {
		return nil, fmt.Errorf("missing font %s", id)
	}
	hash := sha256.Sum256(data)
	if old.hash != hash {
		size := f.bytes - old.bytes + len(data)
		if size > 64<<20 || !ok && len(f.faces) >= 32 {
			return nil, fmt.Errorf("UI font memory limit reached")
		}
		face, err := shaped.Open(data)
		if err != nil {
			return nil, err
		}
		old = loadedFace{face: face, hash: hash, bytes: len(data)}
		f.bytes = size
	}
	old.revision = rev
	if f.faces == nil {
		f.faces = make(map[ids.AssetID]loadedFace)
	}
	f.faces[id] = old
	return old.face, nil
}

func (h *Host) measure(s *screen, i int, width float32) mathx.Vec2 {
	p := &s.template.Items[i]
	e := &p.Element
	if e.Text == "" {
		return mathx.Vec2{}
	}
	st := p.Style(0, nil)
	pad := st.Inset
	req := shaped.Request{Text: e.Text, Language: e.Appearance.Language, Size: min(512, max(1, st.FontSize*s.viewport.TextScale)), Leading: st.Leading, RTL: e.Appearance.RTL}
	if e.Appearance.Wrap && width >= 0 {
		req.Width = max(1, width-pad.Left-pad.Right)
	}
	state := &s.state[i]
	if state.run != req {
		state.run = req
		state.layout = nil
		if !st.Font.IsZero() {
			src, _ := h.assets.(fontSource)
			face, err := h.fonts.load(src, st.Font, s.revision)
			if err == nil {
				var result shaped.Layout
				result, err = h.fonts.shaper.Layout(shaped.Family{face}, req)
				if err == nil {
					state.layout = &result
					state.size = mathx.Vec2{X: result.Width, Y: result.Height}
				}
			}
			if err != nil {
				s.err = err
			}
		}
		if state.layout == nil {
			if f := h.fonts.metrics(); f != nil {
				state.bitmap = req.Text
				if req.Width > 0 {
					state.bitmap = wrapWords(f, state.bitmap, req.Width*f.Size/req.Size)
				}
				state.size = f.Measure(state.bitmap).Scale(req.Size / f.Size)
			}
		}
	}
	return mathx.Vec2{X: state.size.X + pad.Left + pad.Right, Y: state.size.Y + pad.Top + pad.Bottom}
}

func wrapWords(f *text.Font, s string, width float32) string {
	var b strings.Builder
	start := 0
	for i := 0; i <= len(s); i++ {
		if i != len(s) && s[i] != ' ' && s[i] != '\n' {
			continue
		}
		if f.Measure(s[start:i]).X > width {
			if sep := strings.LastIndexByte(s[start:i], ' '); sep >= 0 {
				b.WriteString(s[start : start+sep])
				b.WriteByte('\n')
				start += sep + 1
			}
		}
		if i < len(s) && s[i] == '\n' {
			b.WriteString(s[start : i+1])
			start = i + 1
		}
	}
	b.WriteString(s[start:])
	return b.String()
}

func (f *fontStore) paint(list *draw.List, b mathx.Rect, w *widget, style uidoc.Style, scale float32) error {
	inset := style.Inset
	b.X += inset.Left
	b.Y += inset.Top
	b.W = max(0, b.W-inset.Left-inset.Right)
	b.H = max(0, b.H-inset.Top-inset.Bottom)
	pos := b.Center().Sub(w.size.Scale(.5))
	if w.layout == nil {
		if f.baked != nil {
			list.SetFont(f.baked)
			list.TextScaled(w.bitmap, pos, style.Ink, w.run.Size/f.baked.Size)
		}
		return nil
	}
	px := int(math.Round(float64(max(1, min(512, w.run.Size*scale)))))
	factor := w.run.Size / float32(px)
	for _, line := range w.layout.Lines {
		left := pos.X + (w.size.X-line.Width)*.5
		for _, g := range w.layout.Glyphs[line.First : line.First+line.Count] {
			spr, err := f.atlas.Glyph(g, px)
			if err != nil {
				return err
			}
			if spr.Region.IsZero() {
				continue
			}
			r := mathx.Rect{X: left + g.X + float32(spr.Left)*factor, Y: pos.Y + g.Y + float32(spr.Top)*factor, W: float32(spr.Region.W) * factor, H: float32(spr.Region.H) * factor}
			list.Sampled(spr.Region, r, style.Ink, f.linear)
		}
	}
	return nil
}

func (f *fontStore) current(src fontSource, t *uidoc.Template) bool {
	var seen map[ids.AssetID]bool
	for i := range t.Items {
		id := t.Items[i].Style(0, nil).Font
		if id.IsZero() || seen[id] {
			continue
		}
		if src == nil {
			return false
		}
		raw, ok := src.FontData(id)
		if !ok || sha256.Sum256(raw) != f.faces[id].hash {
			return false
		}
		if seen == nil {
			seen = make(map[ids.AssetID]bool)
		}
		seen[id] = true
	}
	return true
}

func (f *fontStore) check(src fontSource, t *uidoc.Template, rev uint32, coverage bool) error {
	for i := range t.Items {
		p := &t.Items[i]
		style := p.Style(0, nil)
		if style.Font.IsZero() {
			continue
		}
		face, err := f.load(src, style.Font, rev)
		if err != nil {
			return fmt.Errorf("%s (%s): %w", p.Element.Name, p.Element.ID, err)
		}
		if !coverage || p.Element.Text == "" {
			continue
		}
		a := &p.Element.Appearance
		l, err := f.shaper.Layout(shaped.Family{face}, shaped.Request{Text: p.Element.Text, Language: a.Language, Size: style.FontSize, RTL: a.RTL})
		if err != nil {
			return fmt.Errorf("text on %s: %w", p.Element.ID, err)
		}
		if l.Missing > 0 {
			return fmt.Errorf("font %s lacks %d glyphs for %s (%s)", style.Font, l.Missing, p.Element.Name, p.Element.ID)
		}
	}
	return nil
}
