package dialogue

import (
	"cmp"
	"fmt"
	"slices"

	"aego/core/ids"
	"aego/format/aetext"
)

type Portrait struct {
	Sprite, Animation ids.AssetID
}

type speaker struct {
	name, position string
	mirror         bool
	portraits      map[string]Portrait
}

// Presentation is a detached snapshot of a line. A blank SpeakerID denotes narration.
type Presentation struct {
	LineID, TextKey                       string
	SpeakerID, NameKey, Position, Emotion string
	Mirror                                bool
	Portrait                              Portrait
}

func (r *Run) CurrentLine() Presentation {
	if r.Phase() != Line {
		return Presentation{}
	}
	return r.CurrentSpeaker()
}

// CurrentSpeaker also resolves the actor waiting for an answer.
func (r *Run) CurrentSpeaker() Presentation {
	if r.Phase() != Line && r.Phase() != Choice {
		return Presentation{}
	}
	n := &r.graph.nodes[r.at]
	s := r.graph.speakers[n.speaker]
	return Presentation{LineID: n.id, TextKey: n.text, SpeakerID: n.speaker, NameKey: s.name, Position: s.position, Mirror: s.mirror, Emotion: n.emotion, Portrait: s.portraits[n.emotion]}
}

func (g *Graph) cast(root *aetext.Node) error {
	list, ok := root.Field("speakers")
	if !ok {
		return nil
	}
	if list.Kind != aetext.VList || len(list.List) > 128 {
		return fmt.Errorf("speakers must be a list of up to 128 roles")
	}
	g.speakers = make(map[string]speaker, len(list.List))
	for i, item := range list.List {
		if item.Kind != aetext.VStruct {
			return fmt.Errorf("expected speaker at index %d", i)
		}
		b := &aetext.Node{Head: "speaker", Fields: item.Obj}
		if err := checkFields(b, false, "id", "name", "position", "mirror", "portraits"); err != nil {
			return err
		}
		id := stringField(b, "id")
		s := speaker{name: stringField(b, "name"), position: "left"}
		if !validID(id) || !validID(s.name) {
			return fmt.Errorf("speaker %d needs an ID and localized name key", i)
		}
		if _, exists := g.speakers[id]; exists {
			return fmt.Errorf("duplicate speaker %q", id)
		}
		if _, ok := b.Field("position"); ok {
			s.position = stringField(b, "position")
			switch s.position {
			case "left", "center", "right":
			default:
				return fmt.Errorf("speaker %q needs a left, center or right position", id)
			}
		}
		if v, ok := b.Field("mirror"); ok {
			if v.Kind != aetext.VBool {
				return fmt.Errorf("speaker %q mirror must be a boolean", id)
			}
			s.mirror = v.Bool
		}
		if p, ok := b.Field("portraits"); ok {
			if err := s.readPortraits(p); err != nil {
				return fmt.Errorf("speaker %q: %w", id, err)
			}
		}
		g.speakers[id] = s
	}
	return nil
}

func (s *speaker) readPortraits(v aetext.Value) error {
	if v.Kind != aetext.VList || len(v.List) > 64 {
		return fmt.Errorf("expected at most 64 portraits")
	}
	s.portraits = make(map[string]Portrait, len(v.List))
	for i, p := range v.List {
		if p.Kind != aetext.VStruct {
			return fmt.Errorf("expected portrait at index %d", i)
		}
		b := &aetext.Node{Head: "portrait", Fields: p.Obj}
		if err := checkFields(b, false, "emotion", "sprite", "clip"); err != nil {
			return err
		}
		id := stringField(b, "emotion")
		if !validID(id) {
			return fmt.Errorf("portrait %d needs an emotion ID", i)
		}
		if _, ok := s.portraits[id]; ok {
			return fmt.Errorf("duplicate emotion %q", id)
		}
		var portrait Portrait
		for _, field := range []string{"sprite", "clip"} {
			ref, ok := b.Field(field)
			if !ok && field == "clip" {
				continue
			}
			resource, err := ids.ParseAssetID(ref.Str)
			if err != nil || ref.Kind != aetext.VAsset || resource.IsZero() {
				return fmt.Errorf("%q needs a valid %s reference", id, field)
			}
			if field == "sprite" {
				portrait.Sprite = resource
			} else {
				portrait.Animation = resource
			}
		}
		s.portraits[id] = portrait
	}
	if _, ok := s.portraits["neutral"]; len(v.List) > 0 && !ok {
		return fmt.Errorf("missing neutral portrait")
	}
	return nil
}

func (g *Graph) speaking(n *node, b *aetext.Node) error {
	_, hasRole := b.Field("speaker")
	_, hasEmotion := b.Field("emotion")
	if !hasRole && !hasEmotion {
		return nil
	}
	n.speaker = stringField(b, "speaker")
	actor, ok := g.speakers[n.speaker]
	if !ok {
		return fmt.Errorf("unknown speaker %q", n.speaker)
	}
	n.emotion = "neutral"
	if hasEmotion {
		n.emotion = stringField(b, "emotion")
		if !validID(n.emotion) {
			return fmt.Errorf("invalid emotion for %q", n.speaker)
		}
		if _, found := actor.portraits[n.emotion]; !found && n.emotion != "neutral" {
			g.warnings = append(g.warnings, fmt.Sprintf("line %q: speaker %q has no %q portrait, using neutral", n.id, n.speaker, n.emotion))
			n.emotion = "neutral"
		}
	}
	return nil
}

func (g *Graph) Portraits() []Portrait {
	var out []Portrait
	for _, actor := range g.speakers {
		for _, portrait := range actor.portraits {
			out = append(out, portrait)
		}
	}
	slices.SortFunc(out, func(a, b Portrait) int {
		return cmp.Or(compareID(a.Sprite, b.Sprite), compareID(a.Animation, b.Animation))
	})
	return slices.Compact(out)
}

func compareID(a, b ids.AssetID) int { return cmp.Or(cmp.Compare(a.Hi, b.Hi), cmp.Compare(a.Lo, b.Lo)) }

func (g *Graph) Dependencies() []ids.AssetID {
	var out []ids.AssetID
	if !g.screen.IsZero() {
		out = append(out, g.screen)
	}
	for _, p := range g.Portraits() {
		out = append(out, p.Sprite)
		if !p.Animation.IsZero() {
			out = append(out, p.Animation)
		}
	}
	g.EachTake(func(_ string, take Take) { out = append(out, take.Clip) })
	slices.SortFunc(out, compareID)
	return slices.Compact(out)
}
