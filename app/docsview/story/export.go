package story

import (
	"bytes"
	"errors"
	"maps"

	a "go.akarpov.ru/aego/format/aetext"
)

func (s *source) export(c settings, sceneOnly bool) ([]byte, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	files := maps.Clone(s.files)
	root, err := a.Parse(files[scenePath], scenePath)
	if err != nil {
		return nil, err
	}
	var receiver *a.Node
	for _, n := range root.Blocks {
		if comp := n.Block("component", "engine.Script"); comp != nil {
			if r := comp.Block("script", "signal.radio.Receiver"); r != nil {
				receiver = r
				break
			}
		}
	}
	if receiver == nil {
		return nil, errors.New("receiver missing from story")
	}
	receiver.SetField("Lesson", a.String(c.Lesson))
	receiver.SetField("Language", a.String(c.Language))
	receiver.SetField("Muted", a.Bool(c.Mute))
	switch c.Lesson {
	case "dialogue":
		if _, err = s.talk(c); err != nil {
			return nil, err
		}
		receiver.SetField("Asked", a.Bool(c.Asked))
		receiver.SetField("Powered", a.Bool(c.Powered))
		receiver.SetField("Answer", a.String(c.Answer))
	case "line":
		doc, err := s.editLine(c)
		if err != nil {
			return nil, err
		}
		files[linePath] = doc.Text()
		receiver.SetField("Rate", a.Int(int64(c.Speed)))
	case "sequence":
		doc, err := s.editFilm(c)
		if err != nil {
			return nil, err
		}
		files[filmPath] = doc.Text()
		if c.Skip {
			receiver.SetField("SkipAt", a.Int(int64(c.MS)))
		}
	case "music":
		score, err := a.Parse(files[scorePath], scorePath)
		if err != nil {
			return nil, err
		}
		transitions, _ := score.Field("transitions")
		for i, v := range transitions.List {
			n := &a.Node{Fields: v.Obj}
			from, _ := n.Field("from")
			if from.Str == "watch" {
				when := "now"
				if c.Bar {
					when = "bar"
				}
				n.SetField("boundary", a.String(when))
				transitions.List[i].Obj = n.Fields
			}
		}
		score.SetField("transitions", transitions)
		files[scorePath] = a.Write(score)
		receiver.SetField("Layer", a.Bool(c.Stem))
		receiver.SetField("Section", a.String(c.Section))
	case "mix":
		receiver.SetField("Snapshot", a.Bool(c.Snapshot))
		if err = addMixer(c, root, files); err != nil {
			return nil, err
		}
	case "record", "video":
		receiver.SetField("Captions", a.Bool(c.Lesson == "video" && c.Subtitles || c.Lesson == "record" && c.HUD))
		path := "assets/archive." + c.Language + ".mkv.meta"
		meta, err := a.Parse(files[path], path)
		if err != nil {
			return nil, err
		}
		opts := meta.Block("settings", "")
		if opts == nil {
			return nil, errors.New("missing movie settings")
		}
		movie := s.movies[c.Language]
		opts.SetField("poster", a.Int(int64(movie.FrameAt(min(int64(c.MS)*1e6, movie.Duration()-1)))))
		files[path] = a.Write(meta)
	}
	files[scenePath] = a.Write(root)
	if sceneOnly {
		return files[scenePath], nil
	}
	for name, data := range files {
		if bytes.Equal(data, s.files[name]) {
			delete(files, name)
		}
	}
	return s.archive.Replace(files)
}
func addMixer(c settings, root *a.Node, files map[string][]byte) error {
	p, err := a.Parse(files["project.aego"], "project.aego")
	if err != nil {
		return err
	}
	mixer := p.Block("audio.mixer", "")
	if mixer == nil {
		return errors.New("missing project mixer")
	}
	send, err := a.Parse([]byte("send {from=sfx to=echo gain=0 room=tunnel}"), "send")
	if err != nil {
		return err
	}
	mixer.Blocks = append(mixer.Blocks, send)
	files["project.aego"] = a.Write(p)
	extra, err := a.Parse([]byte(`scene version=1 {
 node "15710000000000000000000000000001" name="Listener" {
 transform { position=[0,0] scale=[1,1] }
 component "audio.AudioListener2D" version=1 {active=true}
 }
 node "15710000000000000000000000000002" name="Tunnel" {
 component "audio.AudioSource2D" version=1 {clip=asset("15a10000000000000000000000000001") bus=sfx loop=true playOnStart=true volume=1 pitch=1 spatial=true minDistance=1 maxDistance=10 panWidth=0.85}
 component "audio.AudioZone2D" version=1 {area=[0,-4,8,8] bus=sfx gain=1 fadeTime=0.08 edgeWidth=2 room="echo" send=0}
 }
 }`), "listener")
	if err != nil {
		return err
	}
	extra.Blocks[0].Block("transform", "").SetField("position", a.List(a.Int(int64(c.Listener)), a.Int(0)))
	tunnel := extra.Blocks[1]
	if c.Language == "ru" {
		tunnel.Block("component", "audio.AudioSource2D").SetField("clip", a.AssetRef("15a10000000000000000000000000002"))
	}
	tunnel.Block("component", "audio.AudioZone2D").SetField("send", a.Float32(float32(c.Send)/100))
	root.Blocks = append(root.Blocks, extra.Blocks...)
	return nil
}
