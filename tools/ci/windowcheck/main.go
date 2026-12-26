//go:build aego_gltest && cgo && !aego_nonative && (linux || darwin || windows)

// Command windowcheck exercises SDL on the startup thread, including on macOS.
package main

import (
	"fmt"
	"os"
	"runtime"

	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
)

func main() {
	if err := smoke(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func smoke() error {
	p, err := sdl.New()
	if err != nil {
		return err
	}
	defer p.Shutdown()
	window, err := p.TestInputWindow()
	if err != nil {
		return err
	}
	defer window.Close()
	const text = "界 · ё"
	if !sdl.TestEditKey(input.KeyEnter, true, false, false) || !sdl.TestTextInput(text) ||
		!sdl.TestEditKey(input.KeyEnter, false, false, false) {
		return fmt.Errorf("failed to enqueue input")
	}
	var sequence string
	p.PollEvents(func(e platform.Event) {
		switch {
		case e.Kind == platform.EvKeyDown && e.Key.Scan == input.KeyEnter:
			sequence += "["
		case e.Kind == platform.EvTextInput:
			sequence += string(e.TextBytes())
		case e.Kind == platform.EvKeyUp && e.Key.Scan == input.KeyEnter:
			sequence += "]"
		}
	})
	m := window.Metrics()
	fmt.Printf("%s/%s hidden SDL window %+v, synthetic keyboard and text events\n", runtime.GOOS, runtime.GOARCH, m)
	if m.LogicalW <= 0 || m.LogicalH <= 0 || m.PixelW <= 0 || m.PixelH <= 0 || sequence != "["+text+"]" {
		return fmt.Errorf("missing window dimensions or incorrect SDL event sequence")
	}
	return nil
}
