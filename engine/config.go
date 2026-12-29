package engine

import (
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/platform"
)

var Version = "0.16.0-dev"

type Config struct {
	Title             string
	Width             int
	Height            int
	Fullscreen        bool
	FixedSize         bool
	Hidden            bool
	VSync             platform.VSyncMode
	Headless          bool
	HeadlessFrameTime float64
	// OfflineAudio gives an isolated capture driver sole ownership of the mixer clock.
	OfflineAudio bool
	// FixedFrameTime makes every windowed frame this long whatever the clock says, so a hidden run with screenshots steps like a headless one.
	FixedFrameTime float64
	Debug          bool
	LogLevel       log.Level
	FixedHz        float64
	MaxFrameDelta  float64
	MaxFixedSteps  int
	Workers        int
	// FrameJobs dispatches submitted work in FIFO order at the next frame boundary for offline replay verification.
	FrameJobs bool
	ResRoot   string
	UserRoot  string
	AppID     string
	Seed      uint64
	LoopScope SystemScope
	Trace     bool
}

func (c Config) withDefaults() Config {
	if c.Title == "" {
		c.Title = "aego"
	}
	if c.Width <= 0 {
		c.Width = 1280
	}
	if c.Height <= 0 {
		c.Height = 720
	}
	if c.FixedHz <= 0 {
		c.FixedHz = 60
	}
	if c.MaxFrameDelta <= 0 {
		c.MaxFrameDelta = clock.DefaultMaxFrameDelta
	}
	if c.MaxFixedSteps <= 0 {
		c.MaxFixedSteps = clock.DefaultMaxSteps
	}
	if c.ResRoot == "" {
		c.ResRoot = "res"
	}
	if c.AppID == "" {
		c.AppID = "aego"
	}
	if c.LogLevel == 0 && !c.Debug {
		c.LogLevel = log.Info
	} else if c.Debug && c.LogLevel == 0 {
		c.LogLevel = log.Debug
	}
	if c.LoopScope == 0 {
		c.LoopScope = ScopePlay
	}
	return c
}

func (c Config) validate() error {
	if c.FixedHz <= 0 || c.FixedHz > 1000 {
		return errs.New(errs.EngineConfig, "FixedHz out of range", log.F("value", c.FixedHz))
	}
	if c.Width <= 0 || c.Height <= 0 {
		return errs.New(errs.EngineConfig, "window size must be positive")
	}
	return nil
}

func (c Config) userRoot() string {
	if c.UserRoot != "" {
		return c.UserRoot
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "aego", c.AppID)
}
