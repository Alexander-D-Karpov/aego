package texture

import (
	"image"

	"go.akarpov.ru/aego/gpu"
)

// FrameTexture keeps one immutable RGBA picture resident until the render device or frame changes.
type FrameTexture struct {
	device gpu.Device
	Region Region
	Frame  *image.RGBA
}

func (t *FrameTexture) Close() {
	if t.device != nil && !t.Region.Texture.IsZero() {
		t.device.DestroyTexture(t.Region.Texture)
	}
	*t = FrameTexture{}
}

func (t *FrameTexture) Upload(dev gpu.Device, img *image.RGBA) bool {
	if img == nil {
		return false
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if dev == nil || w < 1 || h < 1 || w > 4096 || h > 4096 || img.Stride != w*4 || len(img.Pix) != w*h*4 {
		return false
	}
	if dev != t.device || int(t.Region.W) != w || int(t.Region.H) != h {
		t.Close()
	}
	if t.Frame != img {
		if t.Region.Texture.IsZero() {
			tex, err := dev.CreateTexture(gpu.TextureDesc{Width: w, Height: h, Format: gpu.TexSRGBA8, Data: img.Pix, Label: "video.frame"})
			if err != nil {
				return false
			}
			t.device = dev
			t.Region = Whole(tex, w, h)
		} else if err := dev.UpdateTextureRegion(t.Region.Texture, gpu.TextureUpdate{Width: w, Height: h, Data: img.Pix}); err != nil {
			return false
		}
		t.Frame = img
	}
	return true
}
