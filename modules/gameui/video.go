package gameui

import (
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/texture"
)

type movieTexture struct {
	texture.FrameTexture
	used bool
}

func (t *movieTexture) close() { t.Close(); t.used = false }

type movieSurfaces struct {
	source   cinematic.Pictures
	textures [4]movieTexture
}

func (m *movieSurfaces) begin(w *engine.World) {
	m.source, _ = engine.ServiceOf[cinematic.Pictures](w, cinematic.VideoID)
	for i := range m.textures {
		m.textures[i].used = false
	}
}
func (m *movieSurfaces) end() {
	m.source = nil
	for i := range m.textures {
		if !m.textures[i].used {
			m.textures[i].close()
		}
	}
}
func (m *movieSurfaces) close() {
	for i := range m.textures {
		m.textures[i].close()
	}
	m.source = nil
}

func (h *Host) imageSource(s *screen, e *uidoc.Element, st *uidoc.Style) (texture.Region, bool) {
	if h.movies.source != nil && e.Kind == "image" {
		img, alpha := h.movies.source.VideoFrame(s.node, e.Name)
		if img != nil {
			// Preserve every texture referenced by this frame until the renderer flushes it.
			var available *movieTexture
			for i := range h.movies.textures {
				t := &h.movies.textures[i]
				if t.Frame == img {
					available = t
					break
				}
				if available == nil && !t.used {
					available = t
				}
			}
			if available != nil && available.Upload(h.fonts.device, img) {
				available.used = true
				st.Tint.A *= alpha
				return available.Region, true
			}
		}
	}
	if !st.Sprite.IsZero() && h.assets != nil {
		return h.assets.Texture(h.Media(st.Sprite))
	}
	return texture.Region{}, false
}
