package dialogue

// MaxHistory limits the per-conversation transcript retained by saves and rewind.
const MaxHistory = 64

// Turn names a presented line or an accepted answer at a choice.
type Turn struct {
	Node, Answer string
}

func (s *State) remember(t Turn) {
	if len(s.History) == MaxHistory {
		copy(s.History, s.History[1:])
		s.History[MaxHistory-1] = t
		return
	}
	s.History = append(s.History, t)
}

func (g *Graph) turnKeys(t Turn) (speaker, text string, ok bool) {
	i, ok := g.index[t.Node]
	if !ok {
		return "", "", false
	}
	n := &g.nodes[i]
	if t.Answer == "" && n.kind == "line" {
		return g.speakers[n.speaker].name, n.text, true
	}
	if n.kind == "choice" && t.Answer != "" {
		for i := range n.options {
			opt := &n.options[i]
			if opt.id == t.Answer {
				return "", opt.text, true
			}
		}
	}
	return "", "", false
}

func (r *Run) HistoryCount() int { return len(r.state.History) }

// History returns current translation keys in chronological order without traversing the graph.
func (r *Run) History(index int) (turn Turn, speaker, text string, ok bool) {
	if uint(index) >= uint(len(r.state.History)) {
		return Turn{}, "", "", false
	}
	turn = r.state.History[index]
	speaker, text, ok = r.graph.turnKeys(turn)
	return
}
