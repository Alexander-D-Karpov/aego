package story

import (
	"context"
	"errors"
	"fmt"
	"strings"

	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
)

func (s *source) editFilm(c settings) (*sequence.Document, error) {
	root, err := a.Parse(s.files[filmPath], filmPath)
	if err != nil {
		return nil, err
	}
	for _, id := range []string{"pay", "issue", "confirm"} {
		marker := byID(root, id)
		if marker == nil {
			return nil, fmt.Errorf("missing %s", id)
		}
		marker.SetField("at", a.Int(int64(media.Tick(c.Marker)*media.Millisecond)))
	}
	lever := byID(root, "Lever")
	if lever == nil {
		return nil, errors.New("missing Lever")
	}
	press := byID(lever, "Press")
	if press == nil {
		return nil, errors.New("missing Press")
	}
	clip, err := sequence.ReadClip(press)
	if err != nil {
		return nil, err
	}
	window, err := clip.Window.Stretch(media.Tick(c.End) * media.Millisecond)
	if err != nil {
		return nil, err
	}
	sequence.WriteWindow(press, window)
	return sequence.Parse(a.Write(root), filmPath)
}

func (s *source) direct(c settings) (result, error) {
	doc, err := s.editFilm(c)
	if err != nil {
		return result{}, err
	}
	prog := doc.Program()
	live, err := prog.Rehearse(map[string]a.Value{"coins": a.Int(7), "rewardCount": a.Int(0), "status": a.String("Ready"), "gateOpen": a.Bool(false)}, sequence.Route{Answers: map[string]string{"question": "open"}, Ready: map[string]bool{"enter": true}})
	if err != nil {
		return result{}, err
	}
	t := media.Tick(c.MS) * media.Millisecond
	signals, err := live.Seek(context.Background(), t)
	if err != nil {
		return result{}, err
	}
	before, _ := live.Global("rewardCount")
	out := result{Before: before.Int, Duration: int64(prog.Duration() / media.Millisecond)}
	order := []string{live.State().Branch}
	for _, v := range signals {
		order = append(order, v.ID)
	}
	for _, frame := range prog.Evaluate(nil, min(t, prog.Duration()-1)) {
		switch frame.Kind {
		case "shot":
			out.Shot = frame.Clip
		case "pose":
			out.Angle = frame.Value
		case "subtitle":
			out.Text = s.translate(frame.Key, c.Language, nil)
		case "video":
			if err := s.picture(c.Language, int(frame.Source/media.Millisecond), &out); err != nil {
				return result{}, err
			}
		}
	}
	if before.Int > 0 {
		order = append(order, "reward")
	}
	if c.Skip {
		order = append(order, "Skip")
		if err := live.Skip(context.Background()); err != nil {
			return result{}, err
		}
	}
	count, _ := live.Global("rewardCount")
	coins, _ := live.Global("coins")
	if count.Int > before.Int {
		order = append(order, "reward")
	}
	out.Rewards = count.Int
	out.Coins = coins.Int
	out.Route = strings.Join(order, " → ")
	return out, nil
}
