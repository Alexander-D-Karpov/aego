package render2d

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func spriteGrid(tb testing.TB, n int) lightingFixture {
	f := lightingTestWorld(tb)
	f.camera("camera", ^uint64(0))
	for i := range n {
		h := f.sprite(fmt.Sprintf("sprite%d", i), 1)
		f.s.SetPosition(h, mathx.Vec2{X: float32(i % 100), Y: float32(i / 100)})
	}
	f.tick()
	if got := len(f.r.Bucket(0).Sprites); got != n {
		tb.Fatalf("extracted sprites = %d, want %d", got, n)
	}
	return f
}

func TestSpriteExtractDoesNotAllocate(t *testing.T) {
	f := spriteGrid(t, 500)
	if n := testing.AllocsPerRun(50, f.tick); n != 0 {
		t.Fatalf("sprite extraction allocates %v times per frame", n)
	}
}

// BenchmarkSpriteExtract measures the extraction games use; the stress-scene demo runs a loop of its own.
func BenchmarkSpriteExtract(b *testing.B) {
	f := spriteGrid(b, 10000)
	b.ReportAllocs()
	for b.Loop() {
		f.tick()
	}
}
