package narrative

import (
	"fmt"

	"go.akarpov.ru/aego/contracts/dialogueui"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

func (s *Service) checkView(owner scene.NodeHandle, g *dialogue.Graph, player int) error {
	roles, required := g.Presenter()
	if !required {
		return nil
	}
	view, ok := engine.ServiceOf[dialogueui.View](s.world, dialogueui.ServiceID)
	if !ok {
		return fmt.Errorf("dialogue: no presenter for screen %s", g.Screen().String())
	}
	t, err := view.DialogueScreen(s.sc.ID(owner), g.Screen(), player)
	if err != nil {
		return fmt.Errorf("dialogue presenter: %w", err)
	}
	return checkRoles(roles, t)
}

func checkRoles(p dialogue.Presenter, t *uidoc.Template) error {
	if t == nil {
		return fmt.Errorf("dialogue presenter missing template")
	}
	labels := map[string]int{p.Message: 0}
	if p.Speaker != "" {
		labels[p.Speaker] = 0
	}
	actions := map[string]int{}
	if p.Advance != "" {
		actions[p.Advance] = 0
	}
	for _, action := range p.Answers {
		actions[action] = 0
	}
	for i := range t.Items {
		e := &t.Items[i].Element
		_, button := actions[e.Action]
		if button {
			actions[e.Action]++
			if e.Kind != "button" || e.Control.ScriptEvent != uidoc.ScriptCommand {
				return fmt.Errorf("dialogue presenter action %q requires an OnUICommand button", e.Action)
			}
		}
		var text, payload bool
		for _, b := range e.Bindings {
			if b.Source != "param" {
				continue
			}
			switch b.Target {
			case "text":
				text = true
				if _, wanted := labels[b.Path]; wanted && e.Kind == "label" {
					labels[b.Path]++
				}
			case "payload":
				payload = true
			}
		}
		if button && (!text || !payload) {
			return fmt.Errorf("dialogue presenter button %q needs text and payload parameters", e.Action)
		}
	}
	for _, path := range []string{p.Message, p.Speaker} {
		if path != "" && labels[path] != 1 {
			return fmt.Errorf("dialogue presenter needs one label bound to %q, found %d", path, labels[path])
		}
	}
	for _, action := range append([]string{p.Advance}, p.Answers...) {
		if action != "" && actions[action] != 1 {
			return fmt.Errorf("dialogue presenter needs one button with action %q, found %d", action, actions[action])
		}
	}
	return nil
}
