package shaped

// RevealEnds maps the number of requested graphemes to a safe logical rune limit.
// A glyph spanning several graphemes appears in full with its first grapheme.
func RevealEnds(text string, layout *Layout) []int {
	runes := []rune(text)
	stops := Boundaries(runes, nil)
	if layout == nil || len(stops) < 3 {
		return stops
	}
	ends := make([]int, len(runes))
	for _, g := range layout.Glyphs {
		if g.Start >= 0 && g.Start < g.End && g.End <= len(runes) {
			ends[g.Start] = max(ends[g.Start], g.End)
		}
	}
	// Extend overlapping shaping and grapheme spans in logical order, including RTL runs.
	for i := 1; i < len(stops); {
		limit := stops[i]
		end := i
		for k := stops[i-1]; k < limit; k++ {
			if ends[k] > limit {
				for stops[end] < ends[k] {
					end++
				}
				limit = stops[end]
			}
		}
		for i <= end {
			stops[i] = limit
			i++
		}
	}
	return stops
}
