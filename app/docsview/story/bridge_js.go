//go:build js && wasm

package story

import (
	"encoding/json"
	"errors"
	"fmt"
	"syscall/js"
)

type studio struct {
	project    *source
	sessions   map[string]*audition
	recordings map[string]*capture
}

func buffer(data []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(a, data)
	return a
}
func response(v result, err error) any {
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	meta, err := json.Marshal(v)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	r := map[string]any{"state": string(meta)}
	if v.Picture != nil {
		r["pixels"] = buffer(v.Picture)
	}
	if v.Sound != nil {
		r["sound"] = buffer(v.Sound)
	}
	if v.Download != nil {
		r["download"] = buffer(v.Download)
	}
	return r
}
func (st *studio) handle(_ js.Value, args []js.Value) (ret any) {
	defer func() {
		if problem := recover(); problem != nil {
			ret = response(result{}, fmt.Errorf("story: %v", problem))
		}
	}()
	if len(args) != 3 {
		return response(result{}, errors.New("missing story command"))
	}
	id, op := args[0].String(), args[1].String()
	if op == "load" {
		n := args[2].Get("byteLength").Int()
		if n <= 0 || n > maxArchive {
			return response(result{}, errors.New("invalid project size"))
		}
		raw := make([]byte, n)
		js.CopyBytesToGo(raw, args[2])
		s, err := openSource(raw)
		if err != nil {
			return response(result{}, err)
		}
		st.project = s
		return response(result{Download: s.files["assets/mira.png"]}, nil)
	}
	var c settings
	body := args[2].String()
	if len(body) > 4096 || json.Unmarshal([]byte(body), &c) != nil || id != c.Lesson || st.project == nil {
		return response(result{}, errors.New("invalid story request"))
	}
	if err := c.check(); err != nil {
		return response(result{}, err)
	}
	return response(st.run(c, op))
}
func (st *studio) run(c settings, op string) (result, error) {
	id, s := c.Lesson, st.project
	switch op {
	case "reset":
		if x := st.sessions[id]; x != nil {
			x.preview.Stop()
		}
		delete(st.sessions, id)
		delete(st.recordings, id)
		return result{}, nil
	case "scene", "archive":
		b, err := s.export(c, op == "scene")
		return result{Download: b}, err
	case "voice":
		b, err := s.audioTrack(c)
		return result{Sound: b}, err
	case "png":
		b, err := s.png(c)
		return result{Download: b}, err
	case "capture":
		x, err := s.record(c)
		if err != nil {
			return result{}, err
		}
		st.recordings[id] = x
	case "step":
	case "draw":
		switch id {
		case "dialogue":
			return s.talk(c)
		case "line":
			return s.line(c)
		case "sequence":
			return s.direct(c)
		case "video", "record":
			return s.video(c)
		case "music", "mix":
			x := st.sessions[id]
			if x == nil {
				var err error
				x, err = s.audition(c)
				if err != nil {
					return result{}, err
				}
				st.sessions[id] = x
			}
			return x.render(c)
		}
	default:
		return result{}, errors.New("unknown action")
	}
	x := st.recordings[id]
	if x == nil {
		return result{}, errors.New("recording cancelled")
	}
	v, err := x.step()
	if err != nil || v.Download != nil {
		delete(st.recordings, id)
	}
	return v, err
}
func Run() {
	st := studio{sessions: map[string]*audition{}, recordings: map[string]*capture{}}
	js.Global().Set("aegoStory", js.FuncOf(st.handle))
	js.Global().Call("aegoStoryReady")
	select {}
}
