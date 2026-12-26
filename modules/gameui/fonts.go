package gameui

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/text/shaped"
	"go.akarpov.ru/aego/ui/draw"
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
	profiles        map[ids.AssetID]loadedProfile
	shaper          shaped.Shaper
	atlas           shaped.Atlas
	timing          *Timing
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

// Reserve the same leading space for layout, wrapping, overflow checks and painting.
func markWidth(kind string) float32 {
	switch kind {
	case "checkbox", "radio":
		return 18
	case "toggle":
		return 29
	}
	return 0
}
func labelWidth(kind string, width float32) float32 {
	if mark := markWidth(kind); mark > 0 && width >= 0 {
		return max(0, width-mark-16)
	}
	return width
}

func (h *Host) measure(s *screen, i int, width float32) mathx.Vec2 {
	h.profile.Measures++
	w := &s.state[i]
	content := s.text(i)
	if w.edit != nil && w.edit.pre.Text != "" {
		content = w.edit.preview
	}
	before := w.run
	kind := s.template.Items[i].Element.Kind
	result := h.measureRun(s, i, labelWidth(kind, width), &w.textRun, content)
	if mark := markWidth(kind); mark > 0 {
		result.X += mark + 16
		result.Y = max(result.Y, 30)
	}
	if w.run != before {
		w.carets = nil
	}
	return result
}

func (h *Host) measureRun(s *screen, i int, width float32, state *textRun, content string) mathx.Vec2 {
	if content == "" {
		*state = textRun{}
		return mathx.Vec2{}
	}
	p := &s.template.Items[i]
	e := &p.Element
	state.align = e.Control.TextAlign
	st := p.Style(0, nil)
	if !st.Font.IsZero() {
		if _, ok := h.fonts.profiles[st.Font]; !ok {
			src, _ := h.assets.(fontSource)
			_, _ = h.fonts.family(src, st.Font, s.revision)
		}
		h.fonts.defaults(p, &st)
	}
	pad := st.Inset
	req := shaped.Request{Text: content, Language: e.Appearance.Language, Size: min(512, max(1, st.FontSize*s.viewport.TextScale)), Leading: st.Leading, RTL: e.Appearance.RTL}
	if h.lang.game != nil {
		if req.Language == "" {
			req.Language = h.Language()
		}
		req.RTL = req.RTL || h.lang.game.RTL()
	}
	if req.RTL {
		switch state.align {
		case "start":
			state.align = "end"
		case "end":
			state.align = "start"
		}
	}
	limit := e.Control.MaxLines
	if e.Kind == "textInput" {
		limit = 0
	}
	if (e.Appearance.Wrap || limit > 0 || e.Kind == "textInput" && e.Control.Multiline) && width >= 0 {
		req.Width = max(1, width-pad.Left-pad.Right)
	}
	return h.typeset(state, req, st, limit, s.revision, &s.err)
}
func (h *Host) typeset(state *textRun, req shaped.Request, st uidoc.Style, limit int, revision uint32, issue *error) mathx.Vec2 {
	pad := st.Inset
	content := req.Text
	if state.run == req && state.lines == limit && state.fontRevision == revision {
		h.profile.TextHits++
	} else {
		h.profile.Shapes++
		timing := &h.profile.Timing
		if timing.Enabled {
			defer timing.end(timing.begin(), &timing.Shape)
		}
		state.lines, state.fontRevision = limit, revision
		state.run = req
		state.truncated = false
		state.layout = nil
		state.stops = nil
		if !st.Font.IsZero() || len(h.lang.faces) > 0 {
			src, _ := h.assets.(fontSource)
			font := st.Font
			if font.IsZero() {
				font = h.lang.faces[0]
			}
			family, err := h.fonts.resolve(src, font, h.lang.faces, revision)
			if err == nil {
				var result shaped.Layout
				result, err = h.fonts.shaper.Layout(family, req)
				if err == nil && limit > 0 && req.Width > 0 && (len(result.Lines) > limit || result.Width > req.Width) {
					suffix := "…"
					if !family[0].Supports('…') {
						suffix = "..."
					}
					fit := func(content string) bool {
						req.Text = content
						result, err = h.fonts.shaper.Layout(family, req)
						return err == nil && len(result.Lines) <= limit && result.Width <= req.Width
					}
					state.truncated = true
					fit(ellipsize(content, suffix, fit))
				}
				if err == nil {
					state.layout = &result
					state.size = mathx.Vec2{X: result.Width, Y: result.Height}
				}
			}
			if err != nil {
				*issue = err
			}
		}
		if state.layout == nil {
			if f := h.fonts.metrics(); f != nil {
				state.bitmap = req.Text
				if req.Width > 0 {
					width := req.Width * f.Size / req.Size
					state.bitmap = wrapWords(f, state.bitmap, width)
					if limit > 0 {
						fits := func(s string) bool { return strings.Count(s, "\n") < limit && f.Measure(s).X <= width }
						if !fits(state.bitmap) {
							suffix := "…"
							if _, ok := f.Glyph('…'); !ok {
								suffix = "..."
							}
							state.truncated = true
							state.bitmap = ellipsize(state.bitmap, suffix, fits)
						}
					}
				}
				state.size = f.Measure(state.bitmap).Scale(req.Size / f.Size)
			}
		}
	}
	return mathx.Vec2{X: state.size.X + pad.Left + pad.Right, Y: state.size.Y + pad.Top + pad.Bottom}
}

func ellipsize(content, suffix string, fits func(string) bool) string {
	runes := []rune(content)
	edges := shaped.Boundaries(runes, nil)
	low, high := 0, len(edges)-1
	if !fits(suffix) {
		return ""
	}
	for low+1 < high {
		mid := (low + high) / 2
		if fits(string(runes[:edges[mid]]) + suffix) {
			low = mid
		} else {
			high = mid
		}
	}
	return string(runes[:edges[low]]) + suffix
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

func (f *fontStore) paint(list *draw.List, b mathx.Rect, w *textRun, style uidoc.Style, scale float32) error {
	inset := style.Inset
	b.X += inset.Left
	b.Y += inset.Top
	b.W = max(0, b.W-inset.Left-inset.Right)
	b.H = max(0, b.H-inset.Top-inset.Bottom)
	pos := b.Center().Sub(w.size.Scale(.5))
	switch w.align {
	case "start":
		pos.X = b.X
	case "end":
		pos.X = b.X + b.W - w.size.X
	}
	limit := w.visibleLimit()
	if limit == 0 {
		return nil
	}
	if w.layout == nil {
		if f.baked != nil {
			list.SetFont(f.baked)
			list.TextScaled(w.visibleBitmap(limit), pos, style.Ink, w.run.Size/f.baked.Size)
			f.underlineBitmap(list, pos, w, limit, style.Ink)
		}
		return nil
	}
	px := int(math.Round(float64(max(1, min(512, w.run.Size*scale)))))
	factor := w.run.Size / float32(px)
	for _, line := range w.layout.Lines {
		left := pos.X + shaped.LineOffset(line.Width, w.size.X, w.align)
		for _, g := range w.layout.Glyphs[line.First : line.First+line.Count] {
			if limit >= 0 && g.End > limit {
				continue
			}
			if w.highlight.highlighted(g.Start, g.End) && g.Advance != 0 {
				x := left + g.X
				list.Line(mathx.V2(x, pos.Y+line.Baseline+2), mathx.V2(x+g.Advance, pos.Y+line.Baseline+2), max(1, w.run.Size/12), style.Ink)
			}
			begin := f.timing.begin()
			spr, err := f.atlas.Glyph(g, px)
			if f.timing != nil {
				f.timing.end(begin, &f.timing.Atlas)
			}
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
		if profile, exists := f.profiles[id]; exists {
			if !ok || sha256.Sum256(raw) != profile.hash {
				return false
			}
			for _, member := range profile.profile.IDs() {
				data, ok := src.FontData(member)
				if !ok || sha256.Sum256(data) != f.faces[member].hash {
					return false
				}
			}
		} else if !ok || sha256.Sum256(raw) != f.faces[id].hash {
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
		family, err := f.family(src, style.Font, rev)
		if err != nil {
			return fmt.Errorf("%s (%s): %w", p.Element.Name, p.Element.ID, err)
		}
		if coverage {
			if profile := f.profiles[style.Font]; profile.profile.Input != "" {
				if err := f.checkString(family, p.Element.Appearance.Language, p.Element.Name, profile.profile.Input); err != nil {
					return err
				}
			}
		}
		if !coverage || p.Element.Text == "" {
			continue
		}
		a := &p.Element.Appearance
		l, err := f.shaper.Layout(family, shaped.Request{Text: p.Element.Text, Language: a.Language, Size: style.FontSize, RTL: a.RTL})
		if err != nil {
			return fmt.Errorf("text on %s: %w", p.Element.ID, err)
		}
		if l.Missing > 0 {
			return fmt.Errorf("font %s lacks %d glyphs for %s (%s)", style.Font, l.Missing, p.Element.Name, p.Element.ID)
		}
	}
	return nil
}

func (f *fontStore) underlineBitmap(list *draw.List, pos mathx.Vec2, w *textRun, limit int, ink mathx.Color) {
	if w.highlight == nil || len(w.highlight.emphasis) == 0 {
		return
	}
	scale := w.run.Size / f.baked.Size
	x, y := pos.X, pos.Y+f.baked.LineHeight*scale-1
	prev := rune(-1)
	i := 0
	for _, r := range w.visibleBitmap(limit) {
		if r == '\n' {
			x, y = pos.X, y+f.baked.LineHeight*scale
			prev = -1
		} else {
			if prev >= 0 {
				x += f.baked.Kern(prev, r) * scale
			}
			to := x + f.baked.Advance(r)*scale
			if to > x && w.highlight.highlighted(i, i+1) {
				list.Line(mathx.V2(x, y), mathx.V2(to, y), max(1, w.run.Size/12), ink)
			}
			x, prev = to, r
		}
		i++
	}
}
