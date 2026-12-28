//go:build aego_gltest && cgo && !aego_nonative

package modulecheck

import (
	"testing"

	"go.akarpov.ru/aego/engine"
)

func TestModuleCombinationNative(t *testing.T) {
	checkModuleCombinations(t, engine.Config{
		Hidden: true, Width: 320, Height: 180, FixedFrameTime: 1.0 / 60,
	})
}
