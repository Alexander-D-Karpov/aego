package dialogue

import (
	"cmp"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

// Expression starts at an absolute media tick relative to the spoken line.
type Expression struct {
	At      mediatime.Tick
	Emotion string
}

const MaxExpressions = 128

func (g *Graph) Expressions(id string) []Expression {
	if i, ok := g.index[id]; ok {
		return slices.Clone(g.nodes[i].expressions)
	}
	return nil
}

func (g *Graph) readExpressions(n *node, b *aetext.Node) error {
	list, ok := b.Field("expressions")
	if !ok {
		return nil
	}
	if n.speaker == "" || list.Kind != aetext.VList || len(list.List) > MaxExpressions {
		return fmt.Errorf("expressions require a speaker and a list of up to %d markers", MaxExpressions)
	}
	role := g.speakers[n.speaker]
	var previous int64
	for i, item := range list.List {
		if item.Kind != aetext.VStruct {
			return fmt.Errorf("invalid expression marker %d", i)
		}
		m := &aetext.Node{Head: "expression", Fields: item.Obj}
		if err := checkFields(m, false, "at", "emotion"); err != nil {
			return err
		}
		t, _ := m.Field("at")
		name := stringField(m, "emotion")
		if t.Kind != aetext.VInt || t.Int <= previous || !validID(name) {
			return fmt.Errorf("expression marker %d needs an emotion and a strictly increasing positive tick", i)
		}
		previous = t.Int
		n.expressions = append(n.expressions, Expression{mediatime.Tick(t.Int), g.resolveEmotion(n, role, name)})
	}
	return nil
}

func (g *Graph) resolveEmotion(n *node, role speaker, name string) string {
	if _, ok := role.portraits[name]; !ok && name != "neutral" {
		g.warnings = append(g.warnings, fmt.Sprintf("line %q: speaker %q has no %q portrait, using neutral", n.id, n.speaker, name))
		return "neutral"
	}
	return name
}

// SpeakerAt returns the current portrait and the local time for its animation without moving the dialogue cursor.
func (r *Run) SpeakerAt(at mediatime.Tick) (Presentation, mediatime.Tick) {
	p := r.CurrentSpeaker()
	if p.SpeakerID == "" || at <= 0 {
		return p, 0
	}
	markers := r.graph.nodes[r.at].expressions
	i, exact := slices.BinarySearchFunc(markers, at, func(m Expression, t mediatime.Tick) int {
		return cmp.Compare(m.At, t)
	})
	if !exact {
		i--
	}
	if i < 0 {
		return p, at
	}
	mark := markers[i]
	p.Emotion = mark.Emotion
	p.Portrait = r.graph.speakers[p.SpeakerID].portraits[mark.Emotion]
	return p, at - mark.At
}
