package gameui

import (
	"image"

	"aego/contracts/cinematic"
	"aego/engine"
	"aego/format/uidoc"
	"aego/gpu"
	"aego/render/texture"
)

type movieTexture struct {
	device gpu.Device
	region texture.Region
	frame  *image.RGBA
	used   bool
}

func (t *movieTexture) close() {
	if t.device != nil && !t.region.Texture.IsZero() {
		t.device.DestroyTexture(t.region.Texture)
	}
	*t = movieTexture{}
}

func (t *movieTexture) upload(dev gpu.Device, img *image.RGBA) bool {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if dev == nil || w < 1 || h < 1 || w > 4096 || h > 4096 || img.Stride != w*4 || len(img.Pix) != w*h*4 {
		return false
	}
	if dev != t.device || int(t.region.W) != w || int(t.region.H) != h {
		t.close()
	}
	if t.frame != img {
		if t.region.Texture.IsZero() {
			tex, err := dev.CreateTexture(gpu.TextureDesc{Width: w, Height: h, Format: gpu.TexSRGBA8, Data: img.Pix, Label: "gameui.video"})
			if err != nil {
				return false
			}
			t.device = dev
			t.region = texture.Whole(tex, w, h)
		} else if err := dev.UpdateTextureRegion(t.region.Texture, gpu.TextureUpdate{Width: w, Height: h, Data: img.Pix}); err != nil {
			return false
		}
		t.frame = img
	}
	t.used = true
	return true
}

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
				if t.frame == img {
					available = t
					break
				}
				if available == nil && !t.used {
					available = t
				}
			}
			if available != nil && available.upload(h.fonts.device, img) {
				st.Tint.A *= alpha
				return available.region, true
			}
		}
	}
	if !st.Sprite.IsZero() && h.assets != nil {
		return h.assets.Texture(h.Media(st.Sprite))
	}
	return texture.Region{}, false
}
