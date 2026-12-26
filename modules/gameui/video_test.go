package gameui

import (
	"image"
	"testing"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/gpu/null"
	"go.akarpov.ru/aego/scene"
)

type uploadProbe struct {
	*null.Device
	first, updated byte
}

func (d *uploadProbe) CreateTexture(desc gpu.TextureDesc) (gpu.TextureHandle, error) {
	if len(desc.Data) > 0 {
		d.first = desc.Data[0]
	}
	return d.Device.CreateTexture(desc)
}
func (d *uploadProbe) UpdateTextureRegion(h gpu.TextureHandle, u gpu.TextureUpdate) error {
	if len(u.Data) > 0 {
		d.updated = u.Data[0]
	}
	return d.Device.UpdateTextureRegion(h, u)
}

type videoProbe struct{ frame *image.RGBA }

func (p *videoProbe) VideoFrame(root scene.NodeHandle, element string) (*image.RGBA, float32) {
	if root.Index == 1 && element == "Feed" {
		return p.frame, .75
	}
	return nil, 0
}
func TestVideoSurfaceLifetime(t *testing.T) {
	w := engine.NewWorld("video")
	dev := &uploadProbe{Device: null.New()}
	p := &videoProbe{image.NewRGBA(image.Rect(0, 0, 8, 4))}
	p.frame.Pix[0] = 201
	w.SetView(cinematic.VideoID, cinematic.Pictures(p))
	h := Host{world: w}
	h.fonts.device = dev
	defer h.close()
	first := screen{node: scene.NodeHandle{Index: 1, Gen: 1}}
	second := screen{node: scene.NodeHandle{Index: 2, Gen: 1}}
	img := uidoc.Element{Kind: "image", Name: "Feed"}
	c := uidoc.Style{Tint: mathx.White}
	h.movies.begin(w)
	if _, ok := h.imageSource(&second, &img, &c); ok {
		t.Fatal("cross output leak")
	}
	a, ok := h.imageSource(&first, &img, &c)
	if !ok || a.W != 8 || a.H != 4 || c.Tint.A != .75 {
		t.Fatal(a, c.Tint)
	}
	desc, ok := dev.TextureInfo(a.Texture)
	if !ok || desc.Format != gpu.TexSRGBA8 || dev.first != 201 {
		t.Fatal("frame upload")
	}
	h.movies.end()
	h.movies.begin(w)
	p.frame = image.NewRGBA(p.frame.Rect)
	p.frame.Pix[0] = 76
	b, ok := h.imageSource(&first, &img, &c)
	if !ok || a.Texture != b.Texture || dev.updated != 76 {
		t.Fatal("texture churn")
	}
	other := null.New()
	h.movies.end()
	h.movies.begin(w)
	h.fonts.device = other
	b, ok = h.imageSource(&first, &img, &c)
	if !ok {
		t.Fatal("device replacement")
	}
	if _, ok := dev.TextureInfo(a.Texture); ok {
		t.Fatal("previous context retained")
	}
	h.movies.end()
	w.RemoveService(cinematic.VideoID)
	h.movies.begin(w)
	if _, ok := h.imageSource(&first, &img, &c); ok {
		t.Fatal("stale frame")
	}
	h.movies.end()
	if _, ok := other.TextureInfo(b.Texture); ok {
		t.Fatal("unused texture retained")
	}
}
