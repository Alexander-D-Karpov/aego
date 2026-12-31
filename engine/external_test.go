package engine

import (
	"errors"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/recorder"
)

func TestExternalFrameRequiresExactOrder(t *testing.T) {
	w := NewWorld("game")
	w.Recorder = recorder.New(10)
	count := 0
	once := func() (int64, error) { count++; return -1, errors.New("private message") }
	w.BeginExternals(nil)
	_, _ = w.External("shop", once)
	events, err := w.EndExternals()
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	w.SetReplaying(true)
	w.BeginExternals(events)
	value, err := w.External("shop", once)
	if err == nil || strings.Contains(err.Error(), "private") || value != -1 {
		t.Fatal(value, err)
	}
	if _, err := w.EndExternals(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "different", "shop"} {
		w.BeginExternals(events)
		if key != "" {
			if key == "shop" {
				_, _ = w.External(key, once)
			}
			if _, err := w.External(key, once); err == nil {
				t.Fatal("unexpected external call", key)
			}
		}
		if _, err := w.EndExternals(); err == nil {
			t.Fatal("missing divergence", key)
		}
	}
	if _, err := w.External("shop", once); err == nil || count != 1 {
		t.Fatal(err, count)
	}
	w.SetReplaying(false)
	w.BeginExternals(nil)
	for i := 0; i < maxExternalCalls+2; i++ {
		_, _ = w.External("shop", once)
	}
	if _, err := w.EndExternals(); err == nil || count != maxExternalCalls+3 {
		t.Fatal(err, count)
	}
}
