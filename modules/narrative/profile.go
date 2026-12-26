package narrative

import (
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
)

type DialogueProfile struct {
	Player, Depth, Options             int
	Node, Command, Wait, VoiceLanguage string
	Phase                              dialogue.Phase
	Step                               int64
}

type SequenceProfile struct {
	Phase            sequence.Phase
	Branch, Fault    string
	Position, Debt   media.Tick
	Paused, Skipping bool
	Progress         sequence.Progress
}

type VideoProfile struct {
	Element string
	Drift   int64
	Player  matroska.PlaybackProfile
}

type Profile struct {
	Dialogues []DialogueProfile
	Sequences []SequenceProfile
	Videos    []VideoProfile
}

func (s *Service) Profile() Profile {
	var out Profile
	for i := range s.sessions {
		x := &s.sessions[i]
		r := x.run
		if r == nil || r.Done() || !s.sc.IsAlive(x.owner) {
			continue
		}
		command, _ := r.Command()
		out.Dialogues = append(out.Dialogues, DialogueProfile{Player: i, Depth: r.Depth(), Options: r.Count(), Node: r.Node(), Command: command, Wait: r.Event(), Phase: r.Phase(), Step: r.Ticket().Step, VoiceLanguage: s.voices[i].take.Language})
	}
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if !x.active() {
			continue
		}
		state := x.run.Snapshot()
		out.Sequences = append(out.Sequences, SequenceProfile{Phase: state.Phase, Branch: state.Branch, Position: state.Cursor, Debt: x.debt, Paused: x.paused, Skipping: state.Skip || x.skip, Progress: x.run.Progress(), Fault: x.fault})
	}
	for i := range s.movies.slots {
		v := &s.movies.slots[i]
		if v.target.name == "" {
			continue
		}
		video := v.player.Profile()
		if v.fault != nil {
			video.Phase = matroska.Failed
			video.Err = v.fault
		}
		out.Videos = append(out.Videos, VideoProfile{Element: v.target.name, Drift: v.drift, Player: video})
	}
	return out
}
