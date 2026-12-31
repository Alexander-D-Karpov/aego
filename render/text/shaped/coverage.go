package shaped

import (
	"unicode"

	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/segmenter"
)

func (f Family) supports(r rune) bool {
	for _, face := range f {
		if face.Supports(r) {
			return true
		}
	}
	return false
}
func (f Family) missing(r rune) bool {
	return !f.supports(r) && !unicode.Is(unicode.Cf, r) && !unicode.Is(unicode.Variation_Selector, r)
}

type paragraph struct {
	runes       []rune
	first, last []int
	lost        int
}

func (p paragraph) source(start, end int) (int, int) {
	if p.first == nil {
		return start, end
	}
	return p.first[start], p.last[end-1]
}

// The authored string remains unchanged. Substitute once per unsupported grapheme, including joined emoji.
func (f Family) prepare(runes []rune) paragraph {
	needsMap := false
	for _, r := range runes {
		if r == '\t' || f.missing(r) {
			needsMap = true
			break
		}
	}
	if !needsMap {
		return paragraph{runes: runes}
	}
	var p paragraph
	emit := func(r rune, start, end int) {
		p.runes = append(p.runes, r)
		p.first = append(p.first, start)
		p.last = append(p.last, end)
	}
	replacement := '�'
	if !f.supports(replacement) {
		for _, r := range []rune{'□', '?'} {
			if f.supports(r) {
				replacement = r
				break
			}
		}
	}
	var seg segmenter.Segmenter
	seg.Init(runes)
	for it := seg.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		if g.Text[0] == '\t' {
			for range 4 {
				emit(' ', g.Offset, g.Offset+1)
			}
			continue
		}
		missing := false
		for _, r := range g.Text {
			if f.missing(r) {
				missing = true
				break
			}
		}
		if missing {
			p.lost++
			emit(replacement, g.Offset, g.Offset+len(g.Text))
			continue
		}
		for j, r := range g.Text {
			emit(r, g.Offset+j, g.Offset+j+1)
		}
	}
	return p
}
