package dialogue

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

// Presenter binds text parameters and input actions independently of element names or hierarchy.
type Presenter struct {
	Message, Speaker, Advance string
	Answers                   []string
}

func (g *Graph) Presenter() (Presenter, bool) {
	p := g.presenter
	p.Answers = slices.Clone(p.Answers)
	return p, p.Message != ""
}

func (g *Graph) readPresenter(n *aetext.Node) error {
	v, ok := n.Field("presenter")
	if !ok {
		return nil
	}
	if g.screen.IsZero() || v.Kind != aetext.VStruct {
		return fmt.Errorf("presenter requires a role map and a screen asset")
	}
	fields := aetext.Node{Head: "presenter", Fields: v.Obj}
	if err := checkFields(&fields, false, "message", "speaker", "advance", "answers"); err != nil {
		return err
	}
	used := map[string]bool{}
	take := func(role string, id string) error {
		if !validID(id) || used[id] {
			return fmt.Errorf("presenter needs a unique %s role, got %q", role, id)
		}
		used[id] = true
		return nil
	}
	p := &g.presenter
	p.Message = stringField(&fields, "message")
	if err := take("message", p.Message); err != nil {
		return err
	}
	if _, yes := fields.Field("speaker"); yes {
		p.Speaker = stringField(&fields, "speaker")
		if err := take("speaker", p.Speaker); err != nil {
			return err
		}
	}
	var line bool
	count := 0
	for i := range g.nodes {
		node := &g.nodes[i]
		line = line || node.kind == "line"
		count = max(count, len(node.options))
	}
	if _, yes := fields.Field("advance"); yes || line {
		p.Advance = stringField(&fields, "advance")
		if err := take("advance", p.Advance); err != nil {
			return err
		}
	}
	if answers, yes := fields.Field("answers"); yes || count != 0 {
		if answers.Kind != aetext.VList || len(answers.List) < count || len(answers.List) > MaxOptions {
			return fmt.Errorf("presenter needs %d..%d answer actions", count, MaxOptions)
		}
		for _, val := range answers.List {
			if val.Kind != aetext.VString {
				return fmt.Errorf("presenter answer must be an action ID")
			}
			if err := take("answer", val.Str); err != nil {
				return err
			}
			p.Answers = append(p.Answers, val.Str)
		}
	}
	return nil
}
