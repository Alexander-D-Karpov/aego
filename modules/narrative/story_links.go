package narrative

import (
	"fmt"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
)

// CheckDialogueLinks checks the supplied graph even when the asset store still contains its saved version.
func CheckDialogueLinks(g *dialogue.Graph, id ids.AssetID, source any) error {
	return (&storyLinks{source: source, graphID: id, graph: g}).check()
}

type storyLinks struct {
	source          any
	graphID, filmID ids.AssetID
	graph           *dialogue.Graph
	film            *sequence.Program
	seen            map[ids.AssetID]int
	height          [sequence.MaxDepth + 1]int
	bytes, edges    int
}

func (l *storyLinks) check() error {
	l.bytes, l.edges = 2*sequence.MaxSource, sequence.MaxEvents
	if l.graph != nil {
		return l.graph.SequenceCalls("", l.sequence)
	}
	if l.film == nil {
		return fmt.Errorf("missing story root")
	}
	return l.sequence("timeline", l.filmID)
}

func (l *storyLinks) spend(id ids.AssetID, data []byte, ok bool) error {
	if !ok {
		return fmt.Errorf("missing story asset %s", id.String())
	}
	l.bytes -= len(data)
	if l.bytes < 0 {
		return fmt.Errorf("story references exceed byte budget at %s", id.String())
	}
	return nil
}

func (l *storyLinks) sequence(node string, id ids.AssetID) error {
	return l.timeline(node, id, 1)
}

func (l *storyLinks) timeline(node string, id ids.AssetID, depth int) error {
	if depth > sequence.MaxDepth || l.edges == 0 {
		return fmt.Errorf("story wait limit at %q → %s", node, id.String())
	}
	l.edges--
	if l.seen == nil {
		l.seen = make(map[ids.AssetID]int)
	}
	height := l.seen[id]
	if height < 0 {
		return fmt.Errorf("cyclic wait at action %q → sequence %s", node, id.String())
	}
	if height > 0 {
		if depth+height-1 > sequence.MaxDepth {
			return fmt.Errorf("story wait limit at %q → %s", node, id.String())
		}
		l.height[depth-1] = max(l.height[depth-1], height+1)
		return nil
	}
	l.seen[id] = -1
	l.height[depth] = 1
	p := l.film
	if p == nil || id != l.filmID {
		src, _ := l.source.(sequence.Source)
		if src == nil {
			return fmt.Errorf("action %q needs a sequence resolver", node)
		}
		data, ok := src.Sequence(id)
		if err := l.spend(id, data, ok); err != nil {
			return fmt.Errorf("action %q: %w", node, err)
		}
		var err error
		p, err = sequence.Decode(data, id.String())
		if err == nil {
			p, err = p.Link(id, sequenceSource{src})
		}
		if err != nil {
			return fmt.Errorf("action %q: %w", node, err)
		}
	}
	err := p.DialogueCalls(func(marker string, graph ids.AssetID, entry string) error {
		if l.edges == 0 {
			return fmt.Errorf("story wait limit at marker %q", marker)
		}
		l.edges--
		g := l.graph
		if g == nil || graph != l.graphID {
			src, _ := l.source.(dialogue.Source)
			if src == nil {
				return fmt.Errorf("marker %q needs a dialogue resolver", marker)
			}
			data, ok := src.Dialogue(graph)
			if err := l.spend(graph, data, ok); err != nil {
				return fmt.Errorf("marker %q: %w", marker, err)
			}
			var err error
			g, err = dialogue.Decode(data, graph.String())
			if err != nil {
				return fmt.Errorf("marker %q: %w", marker, err)
			}
		}
		err := g.SequenceCalls(entry, func(caller string, child ids.AssetID) error { return l.timeline(caller, child, depth+1) })
		if err != nil {
			return fmt.Errorf("sequence %s marker %q → dialogue %s entry %q: %w", id.String(), marker, graph.String(), entry, err)
		}
		return nil
	})
	if err == nil {
		l.seen[id] = l.height[depth]
		l.height[depth-1] = max(l.height[depth-1], l.height[depth]+1)
	}
	return err
}
