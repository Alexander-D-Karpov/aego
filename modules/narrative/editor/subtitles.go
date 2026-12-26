package editor

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/dialogue"
)

type subtitleEdit struct {
	line, selected string
	at, marker     media.Tick
	language, grid int
	playing        bool
	since          float64
	base           media.Tick
	group          map[string]bool
	scroll         float32
}

func (v *graphView) openTitles(id string) {
	v.titles = subtitleEdit{line: id, marker: -1}
	if track := v.graph.Captions(id); track != nil {
		if cues := track.Cues(); len(cues) > 0 {
			v.titles.selected = cues[0].ID
		}
	}
	v.editErr = nil
}

func (v *graphView) titleTrack() *captions.Track {
	if tr := v.graph.Captions(v.titles.line); tr != nil {
		return tr
	}
	tr, _ := captions.Prepare(nil)
	return tr
}

func (v *graphView) writeTitles(rev uint64, tr *captions.Track, err error) error {
	if err != nil {
		return err
	}
	if rev != v.rev || tr == nil {
		return fmt.Errorf("stale subtitle revision")
	}
	line, ok := v.index[v.titles.line]
	if !ok {
		return fmt.Errorf("missing subtitle owner")
	}
	return v.change(func(doc *aetext.Node) error {
		return dialogue.SetCaptions(doc.Blocks[line], tr)
	})
}

func (v *graphView) addTitle() error {
	s := &v.titles
	key := stringValue(v.parsed.Blocks[v.index[s.line]], "text")
	end, err := s.at.Add(2 * media.Second)
	if err != nil {
		return err
	}
	id := fresh()
	tr, err := v.titleTrack().Insert(captions.Cue{ID: id, Start: s.at, End: end, Key: key})
	if err = v.writeTitles(v.rev, tr, err); err == nil {
		s.selected = id
		s.group = nil
	}
	return err
}

func (v *graphView) splitTitle() error {
	s := &v.titles
	tr, err := v.titleTrack().Split(s.selected, fresh(), s.at)
	return v.writeTitles(v.rev, tr, err)
}

func (v *graphView) joinTitle() error {
	t := v.titleTrack()
	left, ok := t.Find(v.titles.selected)
	if ok {
		for _, c := range t.Cues() {
			if left.End == c.Start && left.Region == c.Region {
				next, err := t.Join(left.ID, c.ID, "", "")
				return v.writeTitles(v.rev, next, err)
			}
		}
	}
	return fmt.Errorf("%s", i18n.Tr("editor.dialogue.need_next", "Select the first of two adjacent cues in the same region."))
}

func (v *graphView) trimTitle(start bool) error {
	tr := v.titleTrack()
	c, ok := tr.Find(v.titles.selected)
	if !ok {
		return fmt.Errorf("missing cue")
	}
	if start {
		c.Start = v.titles.at
	} else {
		c.End = v.titles.at
	}
	next, err := tr.Replace(c)
	return v.writeTitles(v.rev, next, err)
}

func (v *graphView) shiftTitles(delta media.Tick) error {
	s := &v.titles
	t := v.titleTrack()
	ids := []string{s.selected}
	for _, c := range t.Cues() {
		if s.group[c.ID] && c.ID != s.selected {
			ids = append(ids, c.ID)
		}
	}
	tr, err := t.Shift(ids, delta)
	return v.writeTitles(v.rev, tr, err)
}

func (v *graphView) editTitle(c captions.Cue) {
	tr, rev, line := v.titleTrack(), v.rev, v.titles.line
	def := i18n.Tr("editor.dialogue.inherit", "Inherit")
	kinds := []string{i18n.Tr("editor.dialogue.speech", "Speech"), i18n.Tr("editor.dialogue.sound", "Sound")}
	kind := kinds[0]
	if c.Sound {
		kind = kinds[1]
	}
	align := c.Style
	if align == "" {
		align = def
	}
	region := c.Region
	if region == "" {
		region = "bottom"
	}
	v.ed.Ask(context.Question{Title: i18n.Tr("editor.dialogue.edit_cue", "Edit subtitle"), Buttons: applyButtons(),
		Fields:  []string{i18n.Tr("editor.dialogue.cue_key", "Translation key"), i18n.Tr("editor.dialogue.name_key", "Display name key"), i18n.Tr("editor.dialogue.category", "Category"), i18n.Tr("editor.dialogue.region", "Region"), i18n.Tr("editor.dialogue.alignment", "Alignment"), i18n.Tr("editor.dialogue.priority", "Priority"), i18n.Tr("editor.dialogue.link_take", "Take ID")},
		Values:  []string{c.Key, c.Speaker, kind, region, align, strconv.Itoa(c.Priority), c.Clip},
		Choices: [][]string{nil, nil, kinds, {"bottom", "top"}, {def, "start", "center", "end"}, nil, nil},
		Submit: func(fields []string) {
			if len(fields) != 7 || v.titles.line != line {
				return
			}
			p, err := strconv.ParseInt(fields[5], 10, 16)
			if err != nil {
				v.editErr = err
				return
			}
			c.Key, c.Speaker, c.Sound, c.Region, c.Style, c.Priority = strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1]), fields[2] == kinds[1], fields[3], fields[4], int(p)
			c.Clip = strings.TrimSpace(fields[6])
			if c.Style == def {
				c.Style = ""
			}
			if c.Region == "bottom" {
				c.Region = ""
			}
			next, err := tr.Replace(c)
			v.editErr = v.writeTitles(rev, next, err)
		},
	})
}

var titleGrids = []media.Rate{{Num: 1000, Den: 1}, {Num: 24, Den: 1}, {Num: 25, Den: 1}, {Num: 24000, Den: 1001}, {Num: 30000, Den: 1001}, {Num: 60, Den: 1}, {Num: 44100, Den: 1}, {Num: 48000, Den: 1}}

func (s *subtitleEdit) seek(at media.Tick) {
	s.playing = false
	s.at = max(0, at)
}
func (s *subtitleEdit) step(n int64) {
	grid := titleGrids[s.grid]
	at, err := grid.Nearest(s.at)
	if err != nil || at == math.MaxInt64 && n > 0 {
		return
	}
	t, err := grid.At(max(0, at+n))
	if err == nil {
		s.seek(t)
	}
}
func (s *subtitleEdit) advance(now float64, end media.Tick) {
	if !s.playing {
		return
	}
	elapsed := max(0, now-s.since) * float64(media.Second)
	if elapsed >= float64(end-s.base) {
		s.seek(end)
		return
	}
	s.at = s.base + media.Tick(elapsed)
}
func stamp(t media.Tick) string {
	ms, _ := titleGrids[0].Nearest(t)
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
