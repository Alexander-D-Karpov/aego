package gameui

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/render/text/shaped"
)

type highlight struct{ start, end int }

// A prepared line can be shared with rewind keys. The cursor lives on the widget.
type reading struct {
	text     string
	times    []int64
	emphasis []highlight
}

// RevealTimes returns per-grapheme timestamps in microseconds for a translated line.
func RevealTimes(text string, ops []locales.Command, rate int) []int64 {
	if len(text) > 65536 || rate < 0 {
		return nil
	}
	return prepareReading(text, ops, rate).times
}

func prepareReading(text string, ops []locales.Command, rate int) *reading {
	line := &reading{text: text}
	runes := []rune(text)
	bounds := shaped.Boundaries(runes, nil)
	line.times = make([]int64, len(bounds)-1)
	var start int64
	var step int64
	var emphasis int
	speed := rate
	for i, at := range bounds {
		for len(ops) > 0 && ops[0].At <= at {
			c := ops[0]
			ops = ops[1:]
			if c.Kind == "em" {
				emphasis = c.At
				continue
			}
			if c.Kind == "/em" {
				if c.At > emphasis {
					line.emphasis = append(line.emphasis, highlight{emphasis, c.At})
				}
				continue
			}
			if step > 0 {
				start = line.times[i-1]
			}
			step = 0
			switch c.Kind {
			case "pause":
				start += int64(c.Value) * 1000
			case "speed":
				speed = c.Value
			case "instant":
				speed = 0
			case "normal":
				speed = rate
			}
		}
		if i == len(line.times) {
			break
		}
		step++
		line.times[i] = start
		if speed > 0 {
			line.times[i] += (step*1000000 + int64(speed) - 1) / int64(speed)
		}
	}
	if rate == 0 {
		clear(line.times)
	}
	return line
}

func (l *reading) duration() int64 {
	if len(l.times) == 0 {
		return 0
	}
	return l.times[len(l.times)-1]
}

func (l *reading) highlighted(start, end int) bool {
	if l == nil || len(l.emphasis) == 0 {
		return false
	}
	i, _ := slices.BinarySearchFunc(l.emphasis, start, func(x highlight, start int) int {
		if x.end <= start {
			return -1
		}
		return 1
	})
	return i < len(l.emphasis) && l.emphasis[i].start < end
}

// TypeLine binds the complete translated phrase and returns its duration in microseconds.
func (h *Host) TypeLine(key string, label ElementRef, args locales.Args, rate, player int64) (int64, error) {
	at, s := h.lookup(label)
	if s == nil || rate < 0 || rate > 240 || player < 0 || player >= 4 || s.root.Player >= 0 && int64(s.root.Player) != player {
		return 0, fmt.Errorf("TypeLine requires a live label, 0–240 graphemes per second and player 0–3")
	}
	item := &s.template.Items[at.index]
	parameter := ""
	for _, b := range item.Element.Bindings {
		if b.Source == "param" && b.Target == "text" && b.Format == "" {
			parameter = b.Path
			break
		}
	}
	if item.Element.Kind != "label" || parameter == "" {
		return 0, fmt.Errorf("TypeLine requires a label bound directly to a text parameter")
	}
	source, _ := engine.ServiceOf[inputactions.GlyphSource](h.world, inputactions.ReaderID)
	result, ops := h.lang.game.Present(key, args, func(action string) string {
		if source == nil {
			return ""
		}
		return source.GlyphP(int(player), action)
	})
	if !result.Found || len(result.Text) > 65536 {
		return 0, fmt.Errorf("invalid or oversized translated line %q", key)
	}
	line := prepareReading(result.Text, ops, int(rate))
	if err := h.SetText(label, parameter, result.Text); err != nil {
		return 0, err
	}
	w := &s.state[at.index]
	w.reading = line
	h.LineTime(label, 0)
	return line.duration(), nil
}

// LineTime seeks presentation only, including backwards across a pause.
func (h *Host) LineTime(label ElementRef, elapsed int64) bool {
	at, s := h.lookup(label)
	if s == nil || elapsed < 0 {
		return false
	}
	w := &s.state[at.index]
	if w.reading == nil {
		return false
	}
	times := w.reading.times
	if len(times) == 0 || elapsed >= times[len(times)-1] {
		w.reveal = 0
		return true
	}
	n, _ := slices.BinarySearch(times, elapsed+1)
	w.reveal = uint32(n + 1)
	return false
}
