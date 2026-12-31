//go:build aego_gltest && linux && cgo && !aego_nonative

package sdl

import (
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/platform"
)

func TestLongSDLSubmission(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Shutdown()
	want := strings.Repeat("x", 31) + "🙂駅" + strings.Repeat("я", 48)
	if !TestTextInput(want) {
		t.Fatal("push")
	}
	var got []string
	p.PollEvents(func(ev platform.Event) {
		if ev.Kind == platform.EvTextInput {
			got = append(got, string(ev.TextBytes()))
		}
	})
	if len(got) != 1 || got[0] != want {
		t.Fatalf("SDL returned %q", got)
	}
}
