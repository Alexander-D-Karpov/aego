//go:build js && !aego_nonative

package engine

import (
	"syscall/js"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/gpu/null"
)

type canvasImage struct {
	js.Value
	revision uint64
}

// Canvas uses the headless device's validated resource handles without compiling shaders.
type canvasDevice struct {
	*null.Device
	main     js.Value
	surfaces map[gpu.TextureHandle]*canvasImage
	linear   map[gpu.SamplerHandle]bool
}

func newCanvasDevice(canvas js.Value) *canvasDevice {
	return &canvasDevice{null.New(), canvas, make(map[gpu.TextureHandle]*canvasImage), make(map[gpu.SamplerHandle]bool)}
}

func (d *canvasDevice) Caps() gpu.Capabilities {
	c := d.Device.Caps()
	c.Renderer = "Canvas 2D"
	c.ESSL = true
	c.OriginBottomLeft = false
	c.TextureArrays = false
	c.MaxArrayTextureLayers = 0
	c.RGBA16FRenderable = false
	return c
}

func (d *canvasDevice) CreateSampler(s gpu.SamplerDesc) (gpu.SamplerHandle, error) {
	h, err := d.Device.CreateSampler(s)
	if err == nil {
		d.linear[h] = s.MagFilter == gpu.FilterLinear
	}
	return h, err
}

func (d *canvasDevice) DestroySampler(h gpu.SamplerHandle) {
	delete(d.linear, h)
	d.Device.DestroySampler(h)
}

func (d *canvasDevice) CanvasLinear(h gpu.SamplerHandle) bool { return d.linear[h] }

func (d *canvasDevice) CanvasSurface(h gpu.TextureHandle, write bool) (js.Value, uint64) {
	if h.IsZero() {
		return d.main, 0
	}
	c := d.surfaces[h]
	if c == nil {
		t, ok := d.TextureInfo(h)
		if !ok || t.Dimension != gpu.Texture2D || t.Format == gpu.TexDepth24Stencil8 {
			return js.Undefined(), 0
		}
		c = &canvasImage{Value: js.Global().Get("document").Call("createElement", "canvas")}
		c.Set("width", t.Width)
		c.Set("height", t.Height)
		d.surfaces[h] = c
	}
	if write {
		c.revision++
	}
	return c.Value, c.revision
}

func (d *canvasDevice) CreateTexture(t gpu.TextureDesc) (gpu.TextureHandle, error) {
	if err := gpu.ValidateTextureDesc(t, d.Caps()); err != nil {
		return gpu.TextureHandle{}, errs.Wrap(err, errs.GPUResource, "canvas texture")
	}
	h, err := d.Device.CreateTexture(t)
	if err == nil && len(t.Data) > 0 {
		d.write(h, t.Format, 0, 0, t.Width, t.Height, t.Data)
	}
	return h, err
}

func (d *canvasDevice) DestroyTexture(h gpu.TextureHandle) {
	if c, ok := d.surfaces[h]; ok {
		c.Set("width", 0)
		delete(d.surfaces, h)
	}
	d.Device.DestroyTexture(h)
}

func (d *canvasDevice) Close() {
	for h, c := range d.surfaces {
		c.Set("width", 0)
		delete(d.surfaces, h)
	}
	clear(d.linear)
	d.Device.Close()
}

func (d *canvasDevice) UpdateTexture(h gpu.TextureHandle, x, y, w, height int, data []byte) {
	_ = d.UpdateTextureRegion(h, gpu.TextureUpdate{X: x, Y: y, Width: w, Height: height, Data: data})
}

func (d *canvasDevice) UpdateTextureRegion(h gpu.TextureHandle, u gpu.TextureUpdate) error {
	if err := d.Device.UpdateTextureRegion(h, u); err != nil {
		return err
	}
	if u.Subresource == (gpu.TextureSubresource{}) {
		t, _ := d.TextureInfo(h)
		d.write(h, t.Format, u.X, u.Y, u.Width, u.Height, u.Data)
	}
	return nil
}

func (d *canvasDevice) write(h gpu.TextureHandle, format gpu.TextureFormat, x, y, w, height int, src []byte) {
	if format != gpu.TexRGBA8 && format != gpu.TexSRGBA8 && format != gpu.TexR8 {
		return
	}
	c, _ := d.CanvasSurface(h, true)
	if !c.Truthy() || w <= 0 || height <= 0 {
		return
	}
	ctx := c.Call("getContext", "2d")
	if !ctx.Truthy() {
		return
	}
	// Limit transient upload storage to a strip and convert premultiplied texels to ImageData.
	rows := max(1, 262144/w)
	buf := make([]byte, 4*w*min(rows, height))
	for start := 0; start < height; start += rows {
		n := min(rows, height-start)
		for i := 0; i < w*n; i++ {
			j := start*w + i
			dst := buf[i*4:][:4]
			if format == gpu.TexR8 {
				dst[0], dst[1], dst[2], dst[3] = 255, 255, 255, src[j]
				continue
			}
			pixel := src[j*4:][:4]
			copy(dst, pixel)
			if a := int(pixel[3]); a != 0 && a != 255 {
				for k := 0; k < 3; k++ {
					dst[k] = byte(min(255, (int(pixel[k])*255+a/2)/a))
				}
			}
		}
		image := ctx.Call("createImageData", w, n)
		js.CopyBytesToJS(image.Get("data"), buf[:4*w*n])
		ctx.Call("putImageData", image, x, y+start)
	}
}

func (d *canvasDevice) ReadPixels(h gpu.TextureHandle, x, y, w, height int, out []byte) error {
	return d.ReadTexturePixels(h, gpu.TextureSubresource{}, x, y, w, height, out)
}

func (d *canvasDevice) ReadTexturePixels(h gpu.TextureHandle, sub gpu.TextureSubresource, x, y, w, height int, out []byte) error {
	if sub != (gpu.TextureSubresource{}) {
		return errs.New(errs.GPUResource, "Canvas 2D supports only the base texture")
	}
	if err := d.Device.ReadTexturePixels(h, sub, x, y, w, height, out); err != nil {
		return err
	}
	c, _ := d.CanvasSurface(h, false)
	return canvasRead(c, x, y, w, height, out)
}

func (d *canvasDevice) ReadTexturePixelsFloat(gpu.TextureHandle, gpu.TextureSubresource, int, int, int, int, []float32) error {
	return errs.New(errs.GPUResource, "Canvas 2D does not support floating point readback")
}

func (d *canvasDevice) ReadBackbuffer(w, h int, out []byte) error {
	return canvasRead(d.main, 0, 0, w, h, out)
}

// CaptureFrame expects bottom-up rows while ImageData starts at the top.
func canvasRead(c js.Value, x, y, w, h int, out []byte) (err error) {
	if !c.Truthy() || w <= 0 || h <= 0 || x < 0 || y < 0 || w > c.Get("width").Int()-x || h > c.Get("height").Int()-y || len(out)/4/w < h {
		return errs.New(errs.GPUResource, "invalid Canvas 2D readback")
	}
	defer func() {
		if e := recover(); e != nil {
			if _, ok := e.(js.Error); !ok {
				panic(e)
			}
			err = errs.New(errs.GPUResource, "browser blocked Canvas 2D readback")
		}
	}()
	data := c.Call("getContext", "2d").Call("getImageData", x, y, w, h).Get("data")
	for j := 0; j < h; j++ {
		start := (h - 1 - j) * w * 4
		js.CopyBytesToGo(out[j*w*4:], data.Call("subarray", start, start+w*4))
	}
	return nil
}
