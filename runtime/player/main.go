//go:build !js

package player

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	goruntime "runtime"

	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/render/recording"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/sdk"
)

func DefaultData() string {
	exe, err := os.Executable()
	if err != nil {
		return bundle.DataDir
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir := filepath.Dir(exe)
	if goruntime.GOOS == "darwin" {
		res := filepath.Join(dir, "..", "Resources", bundle.DataDir)
		if _, err := os.Stat(filepath.Join(res, bundle.ManifestFile)); err == nil {
			return filepath.Clean(res)
		}
	}
	return filepath.Join(dir, bundle.DataDir)
}

func Main(mods ...sdk.Module) {
	fs := flag.NewFlagSet(filepath.Base(os.Args[0]), flag.ExitOnError)
	data := fs.String("data", "", "game data directory, next to the binary when empty")
	profile := fs.String("profile", "", "player settings profile, default when empty")
	windowed := fs.Bool("windowed", false, "start in a window, overriding the player settings")
	fullscreen := fs.Bool("fullscreen", false, "start in fullscreen, overriding the player settings")
	scenePath := fs.String("scene", "", "start scene by asset id or path, for development")
	logFile := fs.String("log", "", "write the log to this file")
	tracePath := fs.String("trace", "", "write a Chrome trace of the last frames to this file on exit")
	replayPath := fs.String("replay", "", "replay an input recording")
	headless := fs.Bool("headless", false, "run without a window")
	frameLimit := fs.Int("frame-limit", 0, "temporary native FPS limit (1–1000), disables VSync for this session")
	frames := fs.Int("frames", 0, "run a fixed number of frames and exit")
	checkWindow := fs.Bool("check-window", false, "hide and restore the game window during a bounded windowed run")
	debugFlag := fs.Bool("debug", false, "verbose logging and gpu debug output")
	seed := fs.Uint64("seed", 0, "world random seed")
	checkpoint := fs.String("observe-checkpoint", "", "observe Checkpoint2D.Reached on the given node ID and print its result as JSON on exit")
	record := fs.String("record", "", "save the game to a new .mkv or .png if the project allows recording")
	seconds := fs.Int("record-seconds", 60, "stop recording after this many seconds (1–900)")
	fps := fs.Int("record-fps", 30, "maximum live capture FPS (1–60)")
	silent := fs.Bool("record-no-audio", false, "omit game audio from recordings")
	quitAfter := fs.Bool("quit-after-record", false, "exit after saving the requested recording and print capture statistics")
	step := stepFlag(fs)
	fs.Parse(os.Args[1:])
	if *checkWindow && (!*windowed || *headless || *frames < 48) {
		fail("--check-window requires --windowed and at least 48 frames")
	}
	if step != nil && *step && !*headless {
		fail("--script-step requires --headless")
	}
	if *frameLimit < 0 || *frameLimit > 1000 || *headless && *frameLimit > 0 {
		fail("--frame-limit requires a graphical session and 1–1000 FPS")
	}
	if *quitAfter && *record == "" {
		fail("--quit-after-record requires --record")
	}
	if *record != "" && (*seconds < 1 || *seconds > 900 || *fps < 1 || *fps > 60) {
		fail("--record-seconds must be 1–900 and --record-fps must be 1–60")
	}
	if *windowed && *fullscreen {
		fail("--windowed and --fullscreen cannot be used together")
	}
	cfg := Config{
		Data: *data, Profile: *profile, Scene: *scenePath, LogFile: *logFile, Trace: *tracePath, Replay: *replayPath,
		scriptStep: step != nil && *step, Headless: *headless, Frames: *frames, Debug: *debugFlag, Seed: *seed, ObserveCheckpoint: *checkpoint,
		checkWindow: *checkWindow,
	}
	switch {
	case *windowed:
		cfg.Window = WindowedMode
	case *fullscreen:
		cfg.Window = FullMode
	}
	if *headless && *frames > 0 {
		cfg.FrameTime = 1.0 / 60
	}
	if cfg.Data == "" {
		cfg.Data = DefaultData()
	} else if abs, err := filepath.Abs(cfg.Data); err == nil {
		cfg.Data = abs
	}
	p, err := Open(cfg, sdk.AdaptAll(mods)...)
	if err != nil {
		fail(err.Error())
	}
	if *frameLimit > 0 {
		if p.Engine.SetVSync(platform.VSyncOff) != platform.VSyncOff {
			p.Close()
			fail("could not turn off VSync for --frame-limit")
		}
		p.Engine.SetFrameLimit(float64(*frameLimit))
	}
	if *record != "" {
		if err := p.StartCapture(CaptureOptions{Path: *record, Seconds: *seconds, FPS: *fps, Audio: !*silent, QuitAfter: *quitAfter}); err != nil {
			p.Close()
			fail(err.Error())
		}
	}
	if err := p.Run(); err != nil {
		fail(err.Error())
	}
	if *quitAfter {
		summary := struct {
			Rendered  uint64
			Recording recording.Status
		}{p.Engine.FrameNumber(), p.CaptureStatus()}
		if err := json.NewEncoder(os.Stdout).Encode(summary); err != nil {
			fail(err.Error())
		}
	}
	if p.checkpoint != nil {
		if err := json.NewEncoder(os.Stdout).Encode(p.checkpoint); err != nil {
			fail(err.Error())
		}
	}
}

func fail(msg string) {
	os.Stderr.WriteString("game: " + msg + "\n")
	os.Exit(1)
}
