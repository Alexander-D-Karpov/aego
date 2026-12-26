//go:build aego_nonative

package engine

import (
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/platform"
)

func newNativePlatform() (platform.Platform, error) {
	return nil, errs.New(errs.EngineConfig, "built with the aego_nonative tag: no window or GPU backend is linked")
}

func newNativeDevice(platform.Window, Config, *log.Logger) (gpu.Device, error) {
	return nil, nil
}
