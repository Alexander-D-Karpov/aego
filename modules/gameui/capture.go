package gameui

import (
	"errors"
	"fmt"
	"strconv"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

// ScreenCapture is isolated from profile preferences, physical devices and command dispatch.
type ScreenCapture struct {
	host     *Host
	pictures cinematic.Pictures
}

func NewScreenCapture(w *engine.World, sc *scene.Scene, language string, pictures cinematic.Pictures) (*ScreenCapture, error) {
	if w == nil || sc == nil || Of(w) != nil {
		return nil, errors.New("gameui: expected a private scene world")
	}
	h := &Host{scene: sc, world: w}
	h.captions.style = defaultCaptionStyle()
	h.EnableCaptions(true, true)
	if err := h.startTranslations(New()); err != nil {
		h.close()
		return nil, err
	}
	if language != "" {
		if err := h.SetLanguage(language); err != nil {
			h.close()
			return nil, err
		}
	}
	w.SetService(ServiceID, h)
	w.SetView(cinematic.VideoID, pictures)
	return &ScreenCapture{host: h, pictures: pictures}, nil
}

func (p *ScreenCapture) Media(id ids.AssetID) ids.AssetID { return p.host.Media(id) }

func (p *ScreenCapture) Close() {
	if p.host == nil {
		return
	}
	w := p.host.world
	w.RemoveService(cinematic.VideoID)
	w.RemoveService(ServiceID)
	p.host.close()
	p.host = nil
}

// Render uses the authored image placement, font shaping, clipping and subtitle layout.
func (p *ScreenCapture) Render(e *engine.Engine, hud bool, keys []string, seconds float32) error {
	h := p.host
	if h == nil {
		return errors.New("gameui: closed capture")
	}
	c := &engine.Context{Engine: e, World: h.world}
	r := frame.Of(c)
	if r == nil || r.Output().Target.IsZero() {
		return errors.New("gameui: missing offscreen target")
	}
	out := r.Output()
	if hud || p.pictures != nil {
		h.BeginInput(inputactions.Surface{Width: out.W, Height: out.H, LogicalW: out.W, LogicalH: out.H, Density: 1})
		h.present(seconds, seconds)
		for _, key := range h.order {
			s, _ := h.arena.Get(key)
			if err := h.ScreenError(s.node); err != nil {
				return err
			}
			if p.pictures == nil {
				continue
			}
			for i, link := range s.links {
				b := link.spec
				if b.Target != "visible" || b.Source != "param" {
					continue
				}
				element := s.template.Items[link.index].Element
				if element.Kind != "image" {
					continue
				}
				img, _ := p.pictures.VideoFrame(s.node, element.Name)
				if img != nil {
					if s.state[link.index].bound == nil {
						return fmt.Errorf("gameui: unbound video %q", element.Name)
					}
					s.state[link.index].bound.collapsed = false
					s.layoutDirty = true
					// Reapply the original binding when this video ends.
					s.links[i].done = false
					s.links[i].seen = ^uint64(0)
				}
			}
		}
	}
	if !hud && p.pictures != nil {
		h.layout(out.W, out.H)
		for _, key := range h.order {
			s, _ := h.arena.Get(key)
			if s.template == nil {
				continue
			}
			for i, item := range s.template.Items {
				if i >= len(s.boxes) {
					break
				}
				img, _ := p.pictures.VideoFrame(s.node, item.Element.Name)
				if img == nil || item.Element.Kind != "image" {
					s.boxes[i].Visible = false
				}
			}
		}
	}
	h.captions.queue = h.captions.queue[:0]
	for i, key := range keys {
		if h.lang.game == nil || !h.Translate(key, nil).Found {
			return fmt.Errorf("gameui: missing caption %q", key)
		}
		if err := h.ShowCaption(Caption{ID: strconv.Itoa(i), Key: key, Player: -1}); err != nil {
			return err
		}
	}
	drawSystem{}.Run(c)
	return nil
}
