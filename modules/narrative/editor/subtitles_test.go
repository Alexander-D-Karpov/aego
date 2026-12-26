package editor

import (
	"bytes"
	"math"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
)

func titleDocument(t *testing.T) *graphView {
	t.Helper()
	v, _ := graphDocuments(t)
	var next port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { next = p })
	if err := v.insert(next, "line", "radio.hail"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.openTitles(v.selected)
	return v
}

func TestSubtitleSourceJournal(t *testing.T) {
	v := titleDocument(t)
	orig := bytes.Clone(v.doc.Source.Code.Bytes())
	s := &v.titles
	s.at = media.Second * 3661
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		v.refresh()
		if v.issue != nil {
			t.Fatal(v.issue)
		}
	}
	check(v.addTitle())
	cue := s.selected
	inserted := bytes.Clone(v.doc.Source.Code.Bytes())
	s.step(1)
	if stamp(s.at) != "01:01:01.001" {
		t.Fatal(stamp(s.at))
	}
	check(v.splitTitle())
	ids := v.titleTrack().Cues()
	if len(ids) != 2 || ids[0].ID != cue || ids[0].End != ids[1].Start {
		t.Fatal(ids)
	}
	s.selectCue(ids[1].ID, true)
	check(v.shiftTitles(-media.Second))
	s.selectCue(cue, false)
	shifted := bytes.Clone(v.doc.Source.Code.Bytes())
	if err := v.trimTitle(false); err == nil || !bytes.Equal(shifted, v.doc.Source.Code.Bytes()) {
		t.Fatal("intersecting trim published")
	}
	check(v.joinTitle())
	combined := v.titleTrack().Cues()
	if len(combined) != 1 || combined[0].ID != cue || combined[0].Start != 3660*media.Second || combined[0].End != 3662*media.Second {
		t.Fatal(combined)
	}
	joined := bytes.Clone(v.doc.Source.Code.Bytes())
	check(v.doc.Binding.Undo())
	if !bytes.Equal(v.doc.Source.Code.Bytes(), shifted) {
		t.Fatal("undo join")
	}
	check(v.doc.Binding.Redo())
	if !bytes.Equal(v.doc.Source.Code.Bytes(), joined) {
		t.Fatal("redo join")
	}
	for range 3 {
		check(v.doc.Binding.Undo())
	}
	if !bytes.Equal(v.doc.Source.Code.Bytes(), inserted) {
		t.Fatal("group transform did not undo in one step")
	}
	check(v.doc.Binding.Undo())
	if !bytes.Equal(v.doc.Source.Code.Bytes(), orig) {
		t.Fatal("undo insert")
	}
}

func TestStaleCueForm(t *testing.T) {
	v := titleDocument(t)
	if err := v.addTitle(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	cue, _ := v.titleTrack().Find(v.titles.selected)
	v.editTitle(cue)
	q := v.ed.TakeQuestions()[0]
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	q.Values[0] = "other.key"
	q.Submit(q.Values)
	if v.editErr == nil {
		t.Fatal("stale dialog replaced undo")
	}
	v.refresh()
	if _, ok := v.titleTrack().Find(cue.ID); ok {
		t.Fatal("cue reappeared")
	}
	if _, err := captions.Prepare([]captions.Cue{cue, cue}); err == nil {
		t.Fatal("duplicate ID")
	}
}

func TestPreviewBoundaries(t *testing.T) {
	s := subtitleEdit{grid: 4}
	for range 30000 {
		s.step(1)
	}
	if s.at != 1001*media.Second {
		t.Fatal("NTSC drift", s.at)
	}
	s.seek(0)
	s.step(-1)
	if s.at != 0 {
		t.Fatal("negative cursor")
	}
	s.since, s.playing = 1, true
	s.advance(1.25, media.Second)
	if s.at != media.Second/4 || !s.playing {
		t.Fatal(s)
	}
	s.advance(4, media.Second)
	if s.at != media.Second || s.playing {
		t.Fatal(s)
	}
	s.at = math.MaxInt64
	s.step(1)
	if s.at < 0 {
		t.Fatal("overflow")
	}
}
