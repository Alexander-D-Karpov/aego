package story

import (
	"errors"
	"slices"
	"strings"

	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/render/text/shaped"
)

func (s *source) talk(c settings) (result, error) {
	status, mask := "Active", int64(0)
	if c.Powered {
		status, mask = "Ready", 3
	}
	trial := dialogue.Trial{Entry: "talk", Globals: []a.Field{
		{Name: "status", Value: a.String(status)}, {Name: "relayMask", Value: a.Int(mask)}, {Name: "asked", Value: a.Bool(c.Asked)},
	}}
	r, _, inspect, err := s.story.Inspect(trial, nil)
	if err != nil {
		return result{}, err
	}
	out := result{Locale: c.Language}
	for i := 0; i < r.Count(); i++ {
		o, _ := r.Offer(i)
		out.Choices = append(out.Choices, choice{o.ID, s.translate(o.Text, c.Language, nil), s.translate(o.Reason, c.Language, nil), o.Enabled})
	}
	if c.Answer != "" {
		routes := r.Routes()
		i := slices.IndexFunc(routes, func(step dialogue.RouteStep) bool { return step.Option == c.Answer })
		if i < 0 {
			return result{}, errors.New("answer unavailable")
		}
		r, _, inspect, err = s.story.Inspect(trial, routes[i:i+1])
		if err != nil {
			return result{}, err
		}
	}
	var route []string
	for _, v := range inspect.Visits {
		route = append(route, v.Node)
	}
	out.Route = strings.Join(route, " → ")
	out.Sprite = r.CurrentSpeaker().Emotion
	out.Text = s.translate(r.Text(), c.Language, nil)
	if r.Done() {
		key := "radio." + r.Result()
		if r.Result() == "back" {
			key = "radio.return"
		}
		out.Text = s.translate(key, c.Language, nil)
	}
	return out, nil
}

func (s *source) editLine(c settings) (*dialogue.Document, error) {
	root, err := a.Parse(s.files[linePath], linePath)
	if err != nil {
		return nil, err
	}
	n := byID(root, "power")
	if n == nil {
		return nil, errors.New("missing operator line")
	}
	n.SetField("emotion", a.String(c.Emotion))
	if err := dialogue.ActivateTake(n, c.Language, c.Take); err != nil {
		return nil, err
	}
	cues, err := captions.Prepare([]captions.Cue{{ID: "call", Key: "radio.request", Start: 0, End: 5 * media.Second, Speaker: "mira"}})
	if err != nil {
		return nil, err
	}
	if err := dialogue.SetCaptions(n, cues); err != nil {
		return nil, err
	}
	return dialogue.Parse(a.Write(root), linePath)
}

func (s *source) line(c settings) (result, error) {
	doc, err := s.editLine(c)
	if err != nil {
		return result{}, err
	}
	g := doc.Graph()
	r, err := g.Start("start", 1, 1, 0)
	if err != nil {
		return result{}, err
	}
	t := media.Tick(c.MS) * media.Millisecond
	face, _ := r.SpeakerAt(t)
	take, ok := g.ActiveTake(face.LineID, c.Language)
	if !ok {
		return result{}, errors.New("missing voice take")
	}
	out := result{Sprite: face.Emotion, Locale: take.Language, Take: take.ID}
	if cue, ok := g.Captions(face.LineID).At(t, false); ok {
		out.Cue = cue.ID + " · " + cue.Key
	}
	var ops []locales.Command
	text := s.translate(face.TextKey, c.Language, &ops)
	times := gameui.RevealTimes(text, ops, c.Speed)
	runes := []rune(text)
	bounds := shaped.Boundaries(runes, nil)
	n, _ := slices.BinarySearch(times, int64(c.MS)*1000+1)
	start, end := bounds[max(n-1, 0)], bounds[n]
	out.Text = string(runes[:start])
	out.Highlight = string(runes[start:end])
	out.Rest = string(runes[end:])
	out.Duration = 5000
	return out, nil
}
