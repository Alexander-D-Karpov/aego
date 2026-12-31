package audio

import (
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/savegame/save"
)

type musicState struct {
	ID       ids.AssetID
	Section  string
	Enabled  []string
	Phase    uint64
	Rate     int
	NextID   ids.AssetID
	Next     string
	Priority int
}

func (s *Service) musicState() *musicState {
	s.updateScore()
	p := s.score
	if p == nil {
		return nil
	}
	st := &musicState{ID: p.id, Rate: s.mixer().SampleRate()}
	if n := p.pending; n != nil {
		st.Next, st.Priority = n.part.section.ID, n.priority
		if n.id != p.id {
			st.NextID = n.id
		}
	}
	if c := p.current; c != nil {
		st.Section = c.section.ID
		st.Phase = c.phase(s.mixer().Transport())
		for _, v := range c.stems {
			if v.Enabled {
				st.Enabled = append(st.Enabled, v.ID)
			}
		}
	}
	return st
}

func (s *Service) restoreMusic(st *musicState) error {
	if st == nil || s.mixer() == nil {
		if s.score != nil {
			s.StopMusic(0)
		}
		return nil
	}
	l, err := s.library()
	if err != nil {
		return err
	}
	m, err := data.Get[MusicScore](l, st.ID)
	if err != nil {
		return err
	}
	if st.Section == "" {
		return s.beginScore(st.ID, m, st.Next, st.Priority, nil)
	}
	for _, id := range st.Enabled {
		if !slices.ContainsFunc(m.Stems, func(x MusicStem) bool { return x.Section == st.Section && x.ID == id }) {
			return fmt.Errorf("audio: saved stem %q is missing", id)
		}
	}
	if !st.NextID.IsZero() {
		next, err := data.Get[MusicScore](l, st.NextID)
		if err != nil {
			return err
		}
		if next.section(st.Next).ID == "" {
			return errors.New("audio: saved replacement section is missing")
		}
	} else if st.Next != "" && !slices.ContainsFunc(m.Transitions, func(x MusicTransition) bool { return x.From == st.Section && x.To == st.Next }) {
		return errors.New("audio: saved music transition is missing")
	}
	if err = s.beginScore(st.ID, m, st.Section, 0, st); err != nil {
		return err
	}
	if st.Next != "" {
		s.score.resumeID = st.NextID
		if st.NextID.IsZero() {
			s.score.resumeID = st.ID
		}
		s.score.resumeNext = st.Next
		s.score.resumePriority = st.Priority
		s.updateScore()
	}
	return nil
}

type musicSection struct{}

func (musicSection) Version() int { return 1 }
func (musicSection) Migrate(*aetext.Node, int, int) error {
	return errors.New("audio: unsupported music save version")
}

func (musicSection) Save(w *engine.World, out *save.Writer) error {
	s := Of(w)
	if s == nil {
		return nil
	}
	st := s.musicState()
	if st == nil {
		return nil
	}
	out.Asset("score", st.ID)
	out.String("section", st.Section)
	out.Int("phase", int64(st.Phase))
	out.Int("rate", int64(st.Rate))
	out.String("next", st.Next)
	if !st.NextID.IsZero() {
		out.Asset("nextScore", st.NextID)
	}
	out.Int("priority", int64(st.Priority))
	for _, id := range st.Enabled {
		out.Block("stem", id)
	}
	return nil
}

func readMusic(n *aetext.Node) (*musicState, error) {
	if n != nil && len(n.Fields) == 0 && len(n.Blocks) == 0 {
		return nil, nil
	}
	invalid := errors.New("audio: invalid score save")
	if n == nil || (len(n.Fields) != 6 && len(n.Fields) != 7) || len(n.Blocks) > maxStems {
		return nil, invalid
	}
	in := save.NewReader(n, nil)
	st := &musicState{ID: in.Asset("score"), Section: in.String("section", ""), Next: in.String("next", "")}
	if len(n.Fields) == 7 {
		st.NextID = in.Asset("nextScore")
		if st.NextID.IsZero() || st.NextID == st.ID || st.Section == "" || st.Next == "" {
			return nil, invalid
		}
	}
	phase, rate, priority := in.Int("phase", -1), in.Int("rate", -1), in.Int("priority", 1<<32)
	if st.ID.IsZero() || phase < 0 || phase > 1<<41 || rate < 8000 || rate > 384000 || priority < -1<<31 || priority >= 1<<31 ||
		st.Section == "" && st.Next == "" || st.Section != "" && !scoreKey(st.Section) || st.Next != "" && !scoreKey(st.Next) {
		return nil, invalid
	}
	for _, name := range []string{"section", "next"} {
		if v, ok := in.Value(name); !ok || v.Kind != aetext.VString {
			return nil, invalid
		}
	}
	st.Phase, st.Rate, st.Priority = uint64(phase), int(rate), int(priority)
	for _, b := range n.Blocks {
		if b == nil || b.Head != "stem" || !scoreKey(b.Label) || len(b.Fields)+len(b.Blocks)+len(b.Attrs) > 0 || slices.Contains(st.Enabled, b.Label) {
			return nil, invalid
		}
		st.Enabled = append(st.Enabled, b.Label)
	}
	return st, nil
}

func (musicSection) ValidateSaved(n *aetext.Node) error { _, err := readMusic(n); return err }
func (musicSection) Load(w *engine.World, in *save.Reader) error {
	st, err := readMusic(in.Node())
	if err != nil {
		return err
	}
	if s := Of(w); s != nil {
		return s.restoreMusic(st)
	}
	return nil
}
func (musicSection) LoadAbsent(w *engine.World) {
	if s := Of(w); s != nil && s.score != nil {
		s.StopMusic(0)
	}
}
