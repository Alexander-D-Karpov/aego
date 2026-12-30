//go:build aego_editor

package docsview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	playmods "go.akarpov.ru/aego/app/assembly/playground"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/docsession"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/ui/widgets"
)

type request struct {
	Delta         *float32          `json:"delta"`
	Operation     string            `json:"operation"`
	Scene         string            `json:"scene"`
	Snapshot      string            `json:"snapshot"`
	Select        string            `json:"select"`
	Code          string            `json:"code"`
	Prefabs       map[string]string `json:"prefabs"`
	Artifacts     []byte            `json:"artifacts"`
	Component     string            `json:"component"`
	Field         string            `json:"field"`
	Script        string            `json:"script"`
	Enabled       *bool             `json:"enabled"`
	Value         json.RawMessage   `json:"value"`
	Fields        []string          `json:"fields"`
	Dependencies  []string          `json:"dependencies"`
	Node          string            `json:"node"`
	Theme         string            `json:"theme"`
	Lang          string            `json:"lang"`
	Frames        int               `json:"frames"`
	FramesPerDraw int               `json:"framesPerDraw"`
	Keys          []string          `json:"keys"`
}

type Reply struct {
	Events     []TryEvent        `json:"events,omitempty"`
	Text       string            `json:"text,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Error      string            `json:"error,omitempty"`
	State      *docsession.State `json:"state,omitempty"`
	Log        []Line            `json:"log,omitempty"`
	Pose       []float64         `json:"pose,omitempty"`
	Inspection *Inspection       `json:"inspection,omitempty"`
	Control    *ControlState     `json:"control,omitempty"`
	Viewport   *Viewport         `json:"viewport,omitempty"`
}

func (a *App) Call(method string, payload []byte) Reply {
	// Bound JSON/base64 expansion before the decoder allocates resource arrays.
	if len(payload) > asset.MaxTryArtifactsBytes*2 {
		return Reply{Error: "documentation request exceeds its byte budget"}
	}
	var req request
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			return Reply{Error: err.Error()}
		}
	}
	s := a.session
	var err error
	switch method {
	case "load":
		mods, derr := playmods.DecodeTry(req.Code)
		if err = derr; err == nil {
			err = a.scripts.use(mods)
		}
		if err == nil {
			err = playmods.MountTry(a.loader, req.Prefabs, req.Artifacts)
		}
		if err == nil {
			err = s.LoadSnapshot([]byte(req.Scene), []byte(req.Snapshot), req.Select)
			if err == nil && a.e.Metrics().LogicalW < stackBelow {
				a.insp.ScrollTo(req.Select)
			}
		}
	case "unload":
		a.insp.ScrollTo("")
		a.events.clear()
		a.cancelControlAdvance()
		a.control.Enabled = false
		a.discardDocumentText()
		a.game.Release()
		s.Unload()
		a.scripts.mods = nil
		a.lines = nil
		*a.clip = docsession.Clipboard{}
		err = playmods.MountTry(a.loader, nil)
	case "tileAuthor":
		err = a.tileAuthor(req.Operation)
	case "restart":
		err = s.Restart()
	case "step":
		if !s.State().Paused {
			err = fmt.Errorf("pause the simulation before stepping")
		} else {
			s.Controller().StepFixed()
		}
	case "reset":
		err = s.Reset()
	case "theme":
		a.SetTheme(req.Theme)
	case "lang":
		widgets.SetTranslator(i18n.Lookup)
		i18n.Default().SetLanguage(req.Lang)
	case "text":
	case "play":
		s.TogglePause()
	case "undo":
		err = s.Undo()
	case "redo":
		err = s.Redo()
	case "scriptEnabled":
		if req.Enabled == nil {
			err = fmt.Errorf("scriptEnabled needs a boolean enabled value")
		} else {
			err = s.SetScriptEnabled(req.Script, *req.Enabled)
		}
	case "set":
		value := bytes.TrimSpace(req.Value)
		if len(value) == 0 || bytes.Equal(value, []byte("null")) {
			err = fmt.Errorf("set needs a typed property value")
		} else if value[0] == '"' {
			var text string
			if err = json.Unmarshal(value, &text); err == nil {
				err = s.SetString(req.Component, req.Field, text)
			}
		} else if (value[0] == '{' || value[0] == '[') && s.CompoundField(req.Component, req.Field) {
			err = s.SetCompound(req.Component, req.Field, value)
		} else if value[0] == '[' {
			// A bounded raw JSON budget also limits allocations before decoding.
			if len(value) > docsession.MaxStringListBytes*8 {
				err = fmt.Errorf("string list exceeds its encoded byte budget")
				break
			}
			var entries []json.RawMessage
			if err = json.Unmarshal(value, &entries); err != nil {
				break
			}
			if len(entries) > docsession.MaxStringListItems {
				err = fmt.Errorf("string list exceeds its item budget")
				break
			}
			if len(entries) > 0 && entries[0][0] != '"' {
				if len(entries) > 4 {
					err = fmt.Errorf("numeric vector exceeds four coordinates")
					break
				}
				coords := make([]float32, len(entries))
				for i, entry := range entries {
					if bytes.Equal(entry, []byte("null")) {
						err = fmt.Errorf("coordinates must be numbers")
						break
					}
					if err = json.Unmarshal(entry, &coords[i]); err != nil {
						break
					}
				}
				if err == nil {
					err = s.SetCoordinates(req.Component, req.Field, coords)
				}
				break
			}
			values := make([]string, len(entries))
			for i, entry := range entries {
				entry = bytes.TrimSpace(entry)
				if len(entry) == 0 || entry[0] != '"' {
					err = fmt.Errorf("string list contains a non-string value")
					break
				}
				if err = json.Unmarshal(entry, &values[i]); err != nil {
					break
				}
			}
			if err == nil {
				err = s.SetStringList(req.Component, req.Field, values)
			}
		} else if bytes.Equal(value, []byte("true")) || bytes.Equal(value, []byte("false")) {
			err = s.SetBool(req.Component, req.Field, value[0] == 't')
		} else {
			var number float64
			if err = json.Unmarshal(value, &number); err == nil {
				err = s.Set(req.Component, req.Field, number)
			}
		}
	case "state":
		st := s.State()
		control := a.control
		return Reply{State: &st, Control: &control}
	case "control":
		if req.Enabled == nil {
			err = fmt.Errorf("control needs a boolean enabled value")
		} else {
			err = a.setControl(*req.Enabled, req.FramesPerDraw)
		}
	case "focusGame":
		v := a.viewport
		if !s.State().Running || a.control.Enabled || a.ui.ModalActive() || a.ui.AnyPopup() ||
			a.ui.Active() != 0 || a.ui.Captured() != 0 || v.Width <= 0 || v.Height <= 0 {
			return Reply{Error: "Game View is unavailable"}
		}
		a.ui.SetFocus(0)
		a.cancelTextInputFence()
		a.captureGameOnPointerDown(mathx.V2(v.X+v.Width/2, v.Y+v.Height/2))
		if !s.Controller().Captured() {
			return Reply{Error: "Game View is not ready"}
		}
		return Reply{}
	case "viewport", "scrollInspector":
		viewport := a.viewport
		if _, err := viewport.pixelRect(viewport.CanvasWidth, viewport.CanvasHeight); err != nil {
			return Reply{Error: err.Error()}
		}
		viewport.Popup = a.ui.AnyPopup() || a.ui.ModalActive()
		if method == "scrollInspector" {
			if req.Delta == nil || *req.Delta < -8192 || *req.Delta > 8192 {
				return Reply{Error: "expected a scroll delta within 8192 pixels"}
			}
			if !s.State().Loaded || viewport.Popup {
				return Reply{Error: "Inspector is unavailable"}
			}
			a.insp.ScrollBy(*req.Delta)
		}
		viewport.Scroll, viewport.ScrollLimit = a.insp.ScrollRange()
		return Reply{Viewport: &viewport}
	case "advance":
		err = a.advanceControl(req.Frames, req.Keys)
	case "pose":
		sc := s.Controller().Scene()
		if sc == nil {
			return Reply{Error: "the scene is not running"}
		}
		h := sc.Find(sc.Root(), req.Node)
		if h.IsZero() || !sc.IsAlive(h) {
			return Reply{Error: "no node " + strconv.Quote(req.Node)}
		}
		p := sc.WorldPosition(h)
		return Reply{Pose: []float64{float64(p.X), float64(p.Y)}}
	case "inspect":
		inspection, err := a.inspectTry(req.Component, req.Fields, req.Dependencies)
		if err != nil {
			return Reply{Error: err.Error()}
		}
		return Reply{Inspection: inspection}
	case "events":
		return Reply{Events: a.events.entries}
	case "log":
		out := Reply{Log: a.lines}
		a.lines = nil
		return out
	default:
		return Reply{Error: "unknown method " + strconv.Quote(method)}
	}
	if err != nil {
		return Reply{Error: err.Error()}
	}
	// A document/world change must not leave a previously queued synthetic gesture pressed or continue applying it to the replacement world.
	switch method {
	case "load", "reset", "restart":
		a.cancelControlAdvance()
		a.discardDocumentText()
	case "play", "undo", "redo", "scriptEnabled", "set", "tileAuthor":
		a.cancelControlAdvance()
		a.cancelTextInputFence()
	case "theme", "lang":
		a.cancelTextInputFence()
	}
	st := s.State()
	text := s.Text()
	return Reply{Text: string(text), Values: Values(text), State: &st}
}

// Values flattens a scene file into the field keys the docs scene tree uses.
func Values(text []byte) map[string]string {
	nodes, err := sceneio.Outline(text)
	if err != nil {
		return nil
	}
	return sceneio.OutlineValues(nodes)
}

func (a *App) Reply(method, payload string) string {
	out, err := json.Marshal(a.Call(method, []byte(payload)))
	if err != nil {
		return `{"error":"cannot encode the reply"}`
	}
	return string(out)
}
