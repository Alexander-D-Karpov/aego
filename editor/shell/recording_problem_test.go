//go:build !js

package shell

import (
	"context"
	"errors"
	"testing"

	"go.akarpov.ru/aego/asset"
	ed "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/problems"
)

func TestRecordingFailureRevision(t *testing.T) {
	s := problems.New()
	r := &gameRecording{app: &App{ctx: &ed.Editor{}}}
	r.watchFailures(s)
	r.trouble(context.Canceled)
	if list, _ := s.Collect(); len(list) != 0 {
		t.Fatal(list)
	}
	full := errors.New("no space left on device")
	r.trouble(full)
	list, rev := s.Collect()
	if len(list) != 1 || list[0].Code != asset.CodeRecording || list[0].BlocksPlay || list[0].Help == "" {
		t.Fatal(list)
	}
	r.trouble(full)
	if list, now := s.Collect(); len(list) != 1 || now != rev {
		t.Fatal(list, now, rev)
	}
	r.unregister()
	if list, _ := s.Collect(); len(list) != 0 {
		t.Fatal(list)
	}
}
