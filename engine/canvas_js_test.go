//go:build js && !aego_nonative

package engine

import (
	"syscall/js"
	"testing"

	"go.akarpov.ru/aego/gpu"
)

func TestCanvasSurfaceRevision(t *testing.T) {
	jsGlobal := js.Global()
	doc := jsGlobal.Get("document")
	defer jsGlobal.Set("document", doc)
	jsGlobal.Set("document", jsGlobal.Get("Function").New(`
 return {createElement() {
 return {getContext() { return {
 createImageData(w,h) {return {data:new Uint8ClampedArray(w*h*4)}},
 putImageData() {}
 } } }
 }}
 `).Invoke())
	d := newCanvasDevice(js.Undefined())
	defer d.Close()
	desc := gpu.TextureDesc{Width: 8, Height: 8, Format: gpu.TexRGBA8, Data: make([]byte, 8*8*4)}
	h, err := d.CreateTexture(desc)
	if err != nil {
		t.Fatal(err)
	}
	c, initial := d.CanvasSurface(h, false)
	if !c.Truthy() || initial == 0 {
		t.Fatal("missing initial upload")
	}
	if _, rev := d.CanvasSurface(h, false); rev != initial {
		t.Fatal("read changed revision")
	}
	d.UpdateTexture(h, 1, 1, 1, 1, []byte{255, 0, 0, 255})
	_, updated := d.CanvasSurface(h, false)
	if updated != initial+1 {
		t.Fatal("stale texture after upload")
	}
	if _, rev := d.CanvasSurface(h, true); rev != updated+1 {
		t.Fatal("stale render target")
	}
	d.DestroyTexture(h)
	if c.Get("width").Int() != 0 {
		t.Fatal("backing store still allocated")
	}
	if old, _ := d.CanvasSurface(h, false); old.Truthy() {
		t.Fatal("destroyed surface still accessible")
	}
}
