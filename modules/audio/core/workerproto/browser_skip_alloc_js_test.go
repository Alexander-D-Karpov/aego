//go:build js && wasm

package workerproto

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/modules/audio/core/mix"
)

// TestBrowserQuietSkipDoesNotAllocateInFrame measures Go allocations during real serialization and acknowledgements, not JS allocations.
func TestBrowserQuietSkipDoesNotAllocateInFrame(t *testing.T) {
	m, err := mix.New(mix.Config{SampleRate: 48000, Voices: 4, Block: 512})
	if err != nil {
		t.Fatal(err)
	}
	b, host := browserFixture(t, m, BrowserOptions{})
	defer b.Terminate()
	host.Call("emit", map[string]any{"type": "ready"})
	if err := b.Quiesce(); err != nil {
		t.Fatal(err)
	}
	browserReply(host)
	if !b.quiesced {
		t.Fatal("fixture did not acknowledge quiescence")
	}
	var failed error
	allocs := testing.AllocsPerRun(100, func() {
		if err := b.QueueSkip(512); err != nil {
			failed = err
			return
		}
		if b.pending == 0 {
			failed = ErrBrowserTransport
			return
		}
		failed = b.controller.Ack(b.pending, nil)
		b.pending = 0
	})
	if failed != nil {
		t.Fatal(failed)
	}
	last := host.Get("sent").Index(host.Get("sent").Length() - 1)
	var request Request
	if last.Get("op").Int() != int(Skip) || json.Unmarshal([]byte(last.Get("input").String()), &request) != nil || request.Frames != 512 {
		t.Fatal("quiet advancement did not send the requested frames")
	}
	if allocs != 0 {
		t.Fatalf("quiet skip allocated %.2f Go objects per frame, want zero", allocs)
	}
}
