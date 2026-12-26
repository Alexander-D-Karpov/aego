// Package shaped positions OpenType glyphs in logical coordinates, independently of a graphics device.
package shaped

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/di"
	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/font"
	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/language"
	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/segmenter"
	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/shaping"
	"go.akarpov.ru/aego/render/text/internal/typelib/ximage/math/fixed"
)

type Face struct {
	face   *font.Face
	ranges []fontpack.Range
}

func (f *Face) Limit(ranges []fontpack.Range) *Face {
	if len(ranges) == 0 {
		return f
	}
	return &Face{face: f.face, ranges: slices.Clone(ranges)}
}

type Metrics struct {
	Units                uint16
	Ascent, Descent, Gap float32
}

func (f *Face) Metrics() Metrics {
	m, _ := f.face.FontHExtents()
	return Metrics{f.face.Upem(), m.Ascender, m.Descender, m.LineGap}
}

// Open keeps a reference to the immutable font bytes. A face and its caches have a single owner.
func Open(data []byte) (result *Face, err error) {
	defer func() {
		if recover() != nil {
			result = nil
			err = fmt.Errorf("malformed OpenType tables")
		}
	}()
	src, _, err := fontpack.Decode(data)
	if err != nil {
		return nil, err
	}
	f, err := font.ParseTTF(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	if f.Upem() < 16 || f.Upem() > 16384 {
		return nil, fmt.Errorf("invalid units per em")
	}
	return &Face{face: f}, nil
}

// Supports checks the font character map before inserting presentation punctuation.
func (f *Face) Supports(r rune) bool {
	if len(f.ranges) != 0 && !slices.ContainsFunc(f.ranges, func(span fontpack.Range) bool { return r >= span.First && r <= span.Last }) {
		return false
	}
	_, ok := f.face.NominalGlyph(r)
	return ok
}

type Family []*Face

func (f Family) ResolveFace(r rune) *font.Face {
	for _, a := range f {
		if a.Supports(r) {
			return a.face
		}
	}
	return f[0].face
}

type Request struct {
	Text, Language       string
	Size, Width, Leading float32
	RTL                  bool
}

type Glyph struct {
	ID            uint32
	RTL           bool
	Face          *Face
	Start, End    int // Source rune interval.
	X, Y, Advance float32
}

type Line struct {
	First, Count            int
	Start                   int
	Baseline, Width, Height float32
}

type Layout struct {
	Glyphs              []Glyph
	Lines               []Line
	Width, Height, Size float32
	Missing             int
}

type Shaper struct {
	hb   shaping.HarfbuzzShaper
	seg  shaping.Segmenter
	wrap shaping.LineWrapper
}

func px(x fixed.Int26_6) float32 { return float32(x) / 64 }

func (s *Shaper) Layout(f Family, r Request) (out Layout, err error) {
	if len(f) == 0 || len(f) > 16 || len(r.Text) > 65536 || !utf8.ValidString(r.Text) || !(r.Size >= 1 && r.Size <= 512 && r.Width >= 0 && r.Width <= 1<<22 && r.Leading >= 0 && r.Leading <= 1024) {
		return Layout{}, fmt.Errorf("invalid type size, width, leading, faces or text")
	}
	for _, face := range f {
		if face == nil || face.face == nil {
			return Layout{}, fmt.Errorf("missing font face")
		}
	}
	defer func() {
		if recover() != nil {
			out = Layout{}
			err = fmt.Errorf("cannot shape text from this font")
		}
	}()
	out.Size = r.Size
	dir := di.DirectionLTR
	if r.RTL {
		dir = di.DirectionRTL
	}
	offset := 0
	for para := range strings.SplitSeq(r.Text, "\n") {
		if para == "" {
			out.Lines = append(out.Lines, Line{First: len(out.Glyphs), Start: offset, Height: r.Size + r.Leading, Baseline: out.Height + r.Size})
			out.Height += r.Size + r.Leading
			offset++
			continue
		}
		raw := []rune(para)
		prepared := f.prepare(raw)
		runes := prepared.runes
		out.Missing += prepared.lost
		runs := s.seg.Split(shaping.Input{Text: runes, RunEnd: len(runes), Size: fixed.Int26_6(math.Round(float64(r.Size) * 64)), Direction: dir, Face: f[0].face, Language: language.NewLanguage(r.Language)}, f)
		shaped := make([]shaping.Output, len(runs))
		for i, run := range runs {
			shaped[i] = s.hb.Shape(run)
		}
		width := r.Width
		if width == 0 {
			width = 1 << 22
		}
		lines, _ := s.wrap.WrapParagraphF(shaping.WrapConfig{Direction: dir}, fixed.Int26_6(max(1, width*64)), runes, shaping.NewSliceIterator(shaped))
		for _, line := range lines {
			slices.SortStableFunc(line, func(a, b shaping.Output) int { return cmp.Compare(a.VisualIndex, b.VisualIndex) })
			var ascent, descent float32
			for _, run := range line {
				ascent = max(ascent, px(run.LineBounds.Ascent))
				descent = max(descent, px(-run.LineBounds.Descent))
			}
			l := Line{First: len(out.Glyphs), Baseline: out.Height + ascent, Height: max(r.Size, ascent+descent) + r.Leading}
			for _, run := range line {
				var face *Face
				for _, item := range f {
					if item.face == run.Face {
						face = item
						break
					}
				}
				if face == nil {
					return Layout{}, fmt.Errorf("unexpected fallback face")
				}
				for _, g := range run.Glyphs {
					if len(out.Glyphs) >= 65536 {
						return Layout{}, fmt.Errorf("text exceeds glyph budget")
					}
					start, end := prepared.source(g.TextIndex(), g.TextIndex()+g.RunesCount())
					if g.GlyphID == 0 {
						out.Missing++
					}
					out.Glyphs = append(out.Glyphs, Glyph{ID: uint32(g.GlyphID), RTL: run.Direction == di.DirectionRTL, Face: face, Start: offset + start, End: offset + end, X: l.Width + px(g.XOffset), Y: l.Baseline - px(g.YOffset), Advance: px(g.Advance)})
					l.Width += px(g.Advance)
				}
			}
			l.Count = len(out.Glyphs) - l.First
			out.Lines = append(out.Lines, l)
			out.Width = max(out.Width, l.Width)
			out.Height += l.Height
		}
		offset += len(raw) + 1
	}
	return out, nil
}

// Boundaries returns extended grapheme boundaries as rune indices, including both endpoints.
func Boundaries(runes []rune, dst []int) []int {
	var seg segmenter.Segmenter
	seg.Init(runes)
	dst = append(dst[:0], 0)
	for it := seg.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		dst = append(dst, g.Offset+len(g.Text))
	}
	return dst
}
