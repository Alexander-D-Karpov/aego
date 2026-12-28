package fuzzy

import (
	"unicode"
	"unicode/utf8"
)

const (
	neg          = -1 << 30
	bonusStart   = 14
	bonusWord    = 10
	bonusCamel   = 9
	bonusConsec  = 6
	bonusCase    = 1
	bonusPrefix  = 20
	gapPenalty   = 1
	leadPenalty  = 3
	lengthWeight = 8
)

func separator(c rune) bool {
	switch c {
	case '/', '.', '_', '-', ' ', ':':
		return true
	}
	return false
}

func bonus(s []rune, i int) int {
	switch {
	case i == 0:
		return bonusStart
	case separator(s[i-1]):
		return bonusWord
	case unicode.IsUpper(s[i]) && !unicode.IsUpper(s[i-1]):
		return bonusCamel
	}
	return 0
}

// Match scores whole characters and returns UTF-8 byte offsets for rendering.
func Match(query, label string, pos []int) (int, []int, bool) {
	pos = pos[:0]
	m, n := utf8.RuneCountInString(query), utf8.RuneCountInString(label)
	if m == 0 {
		return 0, pos, true
	}
	if m > n {
		return 0, pos, false
	}
	// Bound the score table when pasting very long strings into the palette.
	if m > (1<<18)/n {
		r, size := utf8.DecodeRuneInString(query)
		for i, c := range label {
			if unicode.ToLower(c) != unicode.ToLower(r) {
				continue
			}
			pos = append(pos, i)
			query = query[size:]
			if query == "" {
				return 0, pos, true
			}
			r, size = utf8.DecodeRuneInString(query)
		}
		return 0, pos[:0], false
	}
	pattern, s := []rune(query), []rune(label)
	prev := make([]int, n)
	cur := make([]int, n)
	from := make([]int, m*n)
	for i := 0; i < n; i++ {
		prev[i] = neg
		if unicode.ToLower(s[i]) == unicode.ToLower(pattern[0]) {
			prev[i] = bonus(s, i) - min(i, leadPenalty)
			if s[i] == pattern[0] {
				prev[i] += bonusCase
			}
		}
	}
	for j := 1; j < m; j++ {
		g, gk := neg, -1
		for i := 0; i < n; i++ {
			if i >= 2 {
				g -= gapPenalty
				if v := prev[i-2] - gapPenalty; v > g {
					g, gk = v, i-2
				}
			}
			cur[i] = neg
			if unicode.ToLower(s[i]) != unicode.ToLower(pattern[j]) {
				continue
			}
			best, bk := g, gk
			if i >= 1 && prev[i-1] > neg && prev[i-1]+bonusConsec >= best {
				best, bk = prev[i-1]+bonusConsec, i-1
			}
			if best <= neg/2 {
				continue
			}
			cur[i] = best + bonus(s, i)
			if s[i] == pattern[j] {
				cur[i] += bonusCase
			}
			from[j*n+i] = bk
		}
		prev, cur = cur, prev
	}
	end, score := -1, neg
	for i := 0; i < n; i++ {
		if prev[i] > score {
			end, score = i, prev[i]
		}
	}
	if end < 0 || score <= neg/2 {
		return 0, pos, false
	}
	for k := 0; k < m; k++ {
		pos = append(pos, 0)
	}
	for j, i := m-1, end; j >= 0; j-- {
		pos[j] = i
		if j > 0 {
			i = from[j*n+i]
		}
	}
	if pos[0] == 0 {
		score += bonusPrefix
	}
	if n != len(label) {
		j, offset := 0, 0
		for i := range s {
			if pos[j] == i {
				pos[j] = offset
				j++
				if j == len(pos) {
					break
				}
			}
			_, size := utf8.DecodeRuneInString(label[offset:])
			offset += size
		}
	}
	return score - n/lengthWeight, pos, true
}
