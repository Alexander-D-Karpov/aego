// Package captions edits and exchanges subtitle cues on the shared media timeline.
package captions

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mediatime"
)

const (
	MaxCues  = 16384
	MaxBytes = 4 << 20
	MaxText  = 8192
)

// Cue occupies [Start, End). A localized cue has a Key and may carry the source Text for exchange.
type Cue struct {
	ID                           string
	Start, End                   mediatime.Tick
	Key, Text                    string
	Speaker, Style, Region, Clip string
	Sound                        bool
	Priority                     int
}

func (c Cue) Active(t mediatime.Tick) bool { return c.Start <= t && t < c.End }

func plain(s string, limit int, multiline bool) bool {
	if len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if (r < 32 && !(multiline && (r == '\n' || r == '\t'))) || r == 127 {
			return false
		}
	}
	return true
}

func (c Cue) validate() error {
	if c.ID == "" || !plain(c.ID, 128, false) || strings.TrimSpace(c.ID) != c.ID {
		return fmt.Errorf("invalid cue ID")
	}
	if c.Start < 0 || c.End <= c.Start {
		return fmt.Errorf("cue %q needs a non-empty, non-negative interval", c.ID)
	}
	if !plain(c.Text, MaxText, true) || (strings.TrimSpace(c.Text) == "" && strings.TrimSpace(c.Key) == "") {
		return fmt.Errorf("cue %q needs plain text or a translation key", c.ID)
	}
	if !plain(c.Speaker, 512, false) || !plain(c.Key, 512, false) || !plain(c.Style, 128, false) || !plain(c.Region, 128, false) || !plain(c.Clip, 128, false) || c.Priority < -32768 || c.Priority > 32767 {
		return fmt.Errorf("cue %q has invalid metadata", c.ID)
	}
	return nil
}

// Track owns a chronological snapshot. Equal starts retain authoring order.
type Track struct {
	cues  []Cue
	index map[string]int
}

func Prepare(cues []Cue) (*Track, error) {
	if len(cues) > MaxCues {
		return nil, fmt.Errorf("more than %d cues", MaxCues)
	}
	t := &Track{cues: slices.Clone(cues), index: make(map[string]int, len(cues))}
	slices.SortStableFunc(t.cues, func(a, b Cue) int { return cmp.Compare(a.Start, b.Start) })
	n := 0
	for i, c := range t.cues {
		if err := c.validate(); err != nil {
			return nil, err
		}
		n += len(c.ID) + len(c.Text) + len(c.Speaker) + len(c.Key) + len(c.Style) + len(c.Region) + len(c.Clip)
		if n > MaxBytes {
			return nil, fmt.Errorf("subtitle track exceeds %d bytes", MaxBytes)
		}
		if _, exists := t.index[c.ID]; exists {
			return nil, fmt.Errorf("duplicate cue %q", c.ID)
		}
		t.index[c.ID] = i
	}
	return t, nil
}

// At selects the highest-priority active cue in one region. Authored order breaks ties.
func (t *Track) At(tick mediatime.Tick, top bool) (Cue, bool) {
	var result Cue
	for i := range t.cues {
		c := &t.cues[i]
		if c.Start > tick {
			break
		}
		if tick < c.End && (c.Region == "top") == top && (result.ID == "" || c.Priority > result.Priority) {
			result = *c
		}
	}
	return result, result.ID != ""
}

func (t *Track) Cues() []Cue { return slices.Clone(t.cues) }
func (t *Track) Find(id string) (Cue, bool) {
	if i, ok := t.index[id]; ok {
		return t.cues[i], true
	}
	return Cue{}, false
}

func (t *Track) Insert(c Cue) (*Track, error) {
	if len(t.cues) >= MaxCues {
		return nil, fmt.Errorf("subtitle track is full")
	}
	return Prepare(append(slices.Clip(t.cues), c))
}

// Replace changes a cue in place, preserving identity across retiming.
func (t *Track) Replace(c Cue) (*Track, error) {
	at, ok := t.index[c.ID]
	if !ok {
		return nil, fmt.Errorf("unknown cue %q", c.ID)
	}
	cues := t.Cues()
	cues[at] = c
	return Prepare(cues)
}

func (t *Track) Remove(id string) (*Track, error) {
	at, ok := t.index[id]
	if !ok {
		return nil, fmt.Errorf("unknown cue %q", id)
	}
	return Prepare(slices.Delete(t.Cues(), at, at+1))
}

func (t *Track) Shift(ids []string, delta mediatime.Tick) (*Track, error) {
	if len(ids) > len(t.cues) {
		return nil, fmt.Errorf("too many selected cues")
	}
	cues := t.Cues()
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		at, ok := t.index[id]
		if !ok || seen[id] {
			return nil, fmt.Errorf("unknown or repeated cue %q", id)
		}
		seen[id] = true
		c := &cues[at]
		var err error
		if c.Start, err = c.Start.Add(delta); err != nil {
			return nil, err
		}
		if c.End, err = c.End.Add(delta); err != nil {
			return nil, err
		}
	}
	return Prepare(cues)
}

// Split duplicates the translation reference. Authors can assign distinct keys after splitting.
func (t *Track) Split(id, nextID string, at mediatime.Tick) (*Track, error) {
	i, ok := t.index[id]
	if !ok || !t.cues[i].Active(at) || at == t.cues[i].Start {
		return nil, fmt.Errorf("split must lie inside cue %q", id)
	}
	cues := t.Cues()
	next := cues[i]
	next.ID, next.Start = nextID, at
	cues[i].End = at
	return Prepare(append(cues, next))
}

// Join requires an explicit result when merging different lines. Metadata must match.
func (t *Track) Join(left, right, key, text string) (*Track, error) {
	a, ok := t.Find(left)
	b, found := t.Find(right)
	if !ok || !found || a.End != b.Start {
		return nil, fmt.Errorf("join needs touching cues in chronological order")
	}
	b.ID, b.Start, b.End = a.ID, a.Start, a.End
	if key != "" || text != "" {
		a.Key, a.Text = key, text
		b.Key, b.Text = key, text
	}
	if a != b {
		return nil, fmt.Errorf("cue content or metadata differs")
	}
	cues := t.Cues()
	i, j := t.index[left], t.index[right]
	a.End = cues[j].End
	cues[i] = a
	return Prepare(slices.Delete(cues, j, j+1))
}
