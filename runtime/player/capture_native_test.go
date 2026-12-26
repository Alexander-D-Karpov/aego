//go:build !js

package player

import (
	"context"
	"errors"
	"testing"

	"go.akarpov.ru/aego/runtime/bundle"
)

func TestCaptureDisabled(t *testing.T) {
	d := driver{p: &Player{}}
	if n := testing.AllocsPerRun(1000, d.FrameFinished); n != 0 {
		t.Fatalf("disabled capture allocated %g times per frame", n)
	}
	c := &d.p.capture
	if c.buffer != nil || c.live != nil || c.still != nil || c.request != nil {
		t.Fatal("disabled capture retained frame resources")
	}
}

func TestCaptureRequiresOptInAndNewPath(t *testing.T) {
	p := &Player{Data: &bundle.Data{}}
	o := CaptureOptions{Path: "test.mkv"}
	if p.StartCapture(o) == nil {
		t.Fatal("recording enabled by default")
	}
	p.Data.Game.Window.AllowRecording = true
	for _, bad := range []CaptureOptions{{Path: "test.zip"}, {Path: "test.png", Width: 720}, {Path: "test.mkv", FPS: 61}, {Path: "test.mkv", Seconds: 901}} {
		if p.StartCapture(bad) == nil {
			t.Fatal("invalid capture", bad)
		}
	}
	if err := p.StartCapture(o); err != nil {
		t.Fatal(err)
	}
	if p.StartCapture(o) == nil {
		t.Fatal("pending request overwritten")
	}
	p.CancelCapture()
	if st := p.CaptureStatus(); !st.Done || !errors.Is(st.Err, context.Canceled) {
		t.Fatal(st)
	}
	if err := p.StartCapture(o); err != nil {
		t.Fatal(err)
	}
	if err := p.finishCapture(); err == nil {
		t.Fatal("no picture")
	}
	p.cfg.Headless = true
	if p.StartCapture(o) == nil {
		t.Fatal("headless readback")
	}
}
