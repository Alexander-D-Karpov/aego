package render

import (
	"syscall/js"
	"testing"

	"go.akarpov.ru/aego/gpu"
)

func TestCanvasTintReuse(t *testing.T) {
	global := js.Global()
	doc := global.Get("document")
	defer global.Set("document", doc)
	surface := global.Get("Function").New(`
 return { count:0,draws:0,paints:0,
 createElement() {
 this.count++
 const renderer=this
 return { width:300,height:150,getContext() {return {
 clearRect(){},drawImage(){},fillRect(){renderer.paints++}
 }}}
 },
 drawImage(){this.draws++}
 }
 `).Invoke()
	global.Set("document", surface)
	var cache canvasTints
	src := js.Global().Get("Object").New()
	key := tintKey{texture: gpu.TextureHandle{Index: 4, Gen: 1}, version: 1, w: 16, h: 12, color: 0xfffefefe}
	draw := func(paints int) {
		t.Helper()
		cache.draw(surface, src, key)
		if n := surface.Get("paints").Int(); n != paints {
			t.Fatalf("got %d tint operations, want %d", n, paints)
		}
	}
	draw(1)
	draw(1)
	key.version++
	draw(2)
	key.texture.Gen++
	draw(3)
	key.h++
	draw(4)
	key.color--
	draw(5)
	key.x += 0.25
	draw(6)
	draw(6)
	key.w = 49
	draw(7)
	draw(8)
	key.w = 12
	for i := range 2048 {
		key.x = float32(i)
		cache.draw(surface, src, key)
	}
	if n := surface.Get("count").Int(); n > 129 {
		t.Fatalf("unbounded tint surfaces: %d", n)
	}
	if n := surface.Get("draws").Int(); n != 2058 {
		t.Fatalf("expected one output per sprite, got %d", n)
	}
}
