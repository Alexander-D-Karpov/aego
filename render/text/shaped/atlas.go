package shaped

import (
	"fmt"

	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/texture"
)

const PageSize = 1024
const MaxPages = 4

type Sprite struct {
	Region    texture.Region
	Left, Top int
}

type key struct {
	face  *Face
	glyph uint32
	size  int
}

type page struct {
	handle       gpu.TextureHandle
	x, y, height int
	frame        uint64
	glyphs       map[key]Sprite
}

func (p *page) space(w, h int) (int, int, bool) {
	x, y := p.x, p.y
	if x+w > PageSize {
		x = 0
		y += p.height
	}
	return x, y, y+h <= PageSize
}

// Atlas pins each sampled page through submission and evicts only between frames.
type Atlas struct {
	device                       gpu.Device
	frame                        uint64
	pages                        []page
	Hits, Misses, Uploads, Bytes uint64
}

func (a *Atlas) Begin(dev gpu.Device) {
	if a.device != dev {
		a.Close()
		a.device = dev
	}
	a.frame++
}

func (a *Atlas) Close() {
	for i := range a.pages {
		a.device.DestroyTexture(a.pages[i].handle)
	}
	*a = Atlas{}
}

func (a *Atlas) Pages() int { return len(a.pages) }

func (a *Atlas) place(w, h int) (*page, int, int, error) {
	var oldest *page
	for i := range a.pages {
		p := &a.pages[i]
		if x, y, ok := p.space(w, h); ok {
			return p, x, y, nil
		}
		if p.frame != a.frame && (oldest == nil || p.frame < oldest.frame) {
			oldest = p
		}
	}
	if len(a.pages) < MaxPages {
		tex, err := a.device.CreateTexture(gpu.TextureDesc{Width: PageSize, Height: PageSize, Format: gpu.TexRGBA8, Label: "gameui glyphs"})
		if err != nil {
			return nil, 0, 0, err
		}
		a.pages = append(a.pages, page{handle: tex, glyphs: make(map[key]Sprite)})
		oldest = &a.pages[len(a.pages)-1]
	} else if oldest == nil {
		return nil, 0, 0, fmt.Errorf("all visible glyph pages in use")
	} else {
		clear(oldest.glyphs)
		oldest.x, oldest.y, oldest.height = 0, 0, 0
	}
	return oldest, 0, 0, nil
}

func (a *Atlas) Glyph(g Glyph, pixels int) (Sprite, error) {
	k := key{g.Face, g.ID, pixels}
	for i := range a.pages {
		p := &a.pages[i]
		if v, ok := p.glyphs[k]; ok {
			p.frame = a.frame
			a.Hits++
			return v, nil
		}
	}
	if a.device == nil {
		return Sprite{}, fmt.Errorf("font atlas has no active device")
	}
	a.Misses++
	mask, err := g.Face.Raster(g.ID, pixels)
	if err != nil {
		return Sprite{}, err
	}
	w, h := 2, 2
	if mask.Image != nil {
		w += mask.Image.Rect.Dx()
		h += mask.Image.Rect.Dy()
	}
	p, x, y, err := a.place(w, h)
	if err != nil {
		return Sprite{}, err
	}
	var spr Sprite
	if mask.Image != nil {
		rgba := make([]byte, 4*w*h)
		for row := 0; row < h-2; row++ {
			for col := 0; col < w-2; col++ {
				i := 4 * ((row+1)*w + col + 1)
				v := mask.Image.Pix[row*mask.Image.Stride+col]
				rgba[i], rgba[i+1], rgba[i+2], rgba[i+3] = v, v, v, v
			}
		}
		if err := a.device.UpdateTextureRegion(p.handle, gpu.TextureUpdate{X: x, Y: y, Width: w, Height: h, Data: rgba}); err != nil {
			return Sprite{}, err
		}
		a.Uploads++
		a.Bytes += uint64(len(rgba))
		reg := texture.Whole(p.handle, PageSize, PageSize)
		spr = Sprite{reg.Sub(x+1, y+1, w-2, h-2), mask.Left, mask.Top}
	}
	if p.y != y {
		p.height = 0
	}
	p.frame, p.x, p.y, p.height = a.frame, x+w, y, max(h, p.height)
	p.glyphs[k] = spr
	return spr, nil
}
