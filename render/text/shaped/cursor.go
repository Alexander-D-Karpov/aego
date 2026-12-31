package shaped

import (
	"slices"

	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/segmenter"
)

// Cell covers a grapheme's advance in visual order. A mixed-direction boundary can have two caret positions.
type Cell struct {
	Left, Right       int
	X, End, Y, Height float32
}

func WordAt(text []rune, pos int) (int, int) {
	var seg segmenter.Segmenter
	seg.Init(text)
	for it := seg.WordIterator(); it.Next(); {
		word := it.Word()
		end := word.Offset + len(word.Text)
		if word.Offset <= pos && pos < end {
			return word.Offset, end
		}
	}
	bounds := Boundaries(text, nil)
	i, exact := slices.BinarySearch(bounds, pos)
	if !exact {
		i--
	}
	i = min(max(i, 0), len(bounds)-1)
	return bounds[i], bounds[min(i+1, len(bounds)-1)]
}

func LineOffset(line, width float32, align string) float32 {
	switch align {
	case "start":
		return 0
	case "end":
		return width - line
	}
	return (width - line) * .5
}

// Cells splits ligature advances at grapheme boundaries, never between a base and its marks.
func (l *Layout) Cells(text string, align string) []Cell {
	edges := Boundaries([]rune(text), nil)
	cells := make([]Cell, 0, len(edges))
	y := float32(0)
	for _, line := range l.Lines {
		x := LineOffset(line.Width, l.Width, align)
		glyphs := l.Glyphs[line.First : line.First+line.Count]
		if len(glyphs) == 0 {
			cells = append(cells, Cell{line.Start, line.Start, x, x, y, line.Height})
		}
		for i := 0; i < len(glyphs); {
			g := glyphs[i]
			a, exact := slices.BinarySearch(edges, g.Start)
			if !exact {
				a = max(0, a-1)
			}
			b, _ := slices.BinarySearch(edges, g.End)
			b = min(len(edges)-1, max(a+1, b))
			start := x
			for i < len(glyphs) && glyphs[i].Start >= edges[a] && glyphs[i].Start < edges[b] {
				x += glyphs[i].Advance
				i++
			}
			if b <= a {
				i++
				continue
			}
			for k := 0; k < b-a; k++ {
				from, to := a+k, a+k+1
				if g.RTL {
					from, to = b-k, b-k-1
				}
				left := start + (x-start)*float32(k)/float32(b-a)
				right := start + (x-start)*float32(k+1)/float32(b-a)
				cells = append(cells, Cell{edges[from], edges[to], left, right, y, line.Height})
			}
		}
		y += line.Height
	}
	return cells
}
