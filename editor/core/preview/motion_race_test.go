package preview

import (
	"image"
	"sync"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

// Card handlers run on workers while the editor can replace its source list.
func TestCardBlitDoesNotReadMutableSources(t *testing.T) {
	s := New(Deps{})
	c := s.input(asset.Entry{}, nil)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		<-start
		for i := range 1000 {
			s.sources = map[ids.AssetID]sourceFile{{Lo: uint64(i + 1)}: {}}
		}
	})
	close(start)
	for range 1000 {
		if _, err := c.Blit(asset.BuiltinWhite, image.Rect(0, 0, 16, 16)); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
