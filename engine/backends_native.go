//go:build !aego_nonative && !js

package engine

import (
	"unsafe"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/gpu/gl33"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/sdl"
)

type glWindow interface {
	GLProcAddress(name string) unsafe.Pointer
}

func newNativePlatform() (platform.Platform, error) {
	p, err := sdl.New()
	if err != nil {
		return nil, err
	}
	return p, nil
}

func newNativeDevice(win platform.Window, cfg Config, l *log.Logger) (gpu.Device, error) {
	gw, ok := win.(glWindow)
	if !ok {
		return nil, nil
	}
	d, err := gl33.New(gw.GLProcAddress, gl33.Options{Debug: cfg.Debug, Log: l})
	if err != nil {
		return nil, err
	}
	return d, nil
}
