//go:build !js

package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"runtime"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/render/recording"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/tests/clockmovie"
	"go.akarpov.ru/aego/tests/storyreplay"
)

type localizedRun struct {
	storyreplay.CrewResult
	Sound      string
	Samples    int64
	FramesRead int
}

func playLocalized(data, language string) (localizedRun, error) {
	var report localizedRun
	input := new(storyreplay.CrewInput)
	p, err := player.Open(player.Config{Headless: true, Data: data, Seed: 42, Logger: log.Nop(), NoProfile: true, FrameTime: 1.0 / 60}, sdk.Adapt(input))
	if err != nil {
		return report, err
	}
	defer p.Close()
	session := storyreplay.Session{Engine: p.Engine, Scene: p.Scene, Scripts: p.Scripts, Step: p.Step}
	report.CrewResult, err = session.Crew(input, p.Loader, language, "open")
	if err != nil {
		return report, err
	}
	var id ids.AssetID
	for _, entry := range p.Data.Index.Entries() {
		if entry.Source == "assets/archive."+language+".mkv" {
			id = entry.ID
			break
		}
	}
	if id.IsZero() {
		return report, fmt.Errorf("missing exported archive for %s", language)
	}
	src, err := p.Loader.Video(id)
	if err != nil {
		return report, err
	}
	clip, reader, err := src.Open(context.Background())
	if err != nil {
		return report, err
	}
	defer reader.Close()
	if clip.Format() != (matroska.Format{Width: 320, Height: 180, Rate: 48000, Channels: 1}) || clip.Frames() != 72 || clip.Samples() != 144000 {
		return report, fmt.Errorf("unexpected archive format %+v", clip.Format())
	}
	if err := clip.CheckPictures(); err != nil {
		return report, err
	}
	report.FramesRead = clip.Frames()
	pcm := make([]int16, clip.Samples())
	if n, err := clip.ReadPCM(pcm, 0); err != nil || n != len(pcm) {
		return report, fmt.Errorf("archive PCM length %d: %v", n, err)
	}
	var audible bool
	for _, v := range pcm {
		if v > 1000 || v < -1000 {
			audible = true
			break
		}
	}
	if !audible {
		return report, fmt.Errorf("silent archive track for %s", language)
	}
	sound, err := binary.Append(nil, binary.LittleEndian, pcm)
	if err != nil {
		return report, err
	}
	report.Sound = fmt.Sprintf("%x", sha256.Sum256(sound))
	report.Samples = int64(len(pcm))
	return report, nil
}

// Hosted native runners can exercise the exported data without a GL context or an audio device.
func portableMedia(data, path string) error {
	var runs []localizedRun
	for _, language := range []string{"en", "ru"} {
		take, err := playLocalized(data, language)
		if err != nil {
			return err
		}
		runs = append(runs, take)
	}
	if runs[0].Sound == runs[1].Sound || runs[0].Caption == runs[1].Caption {
		return fmt.Errorf("archive locale was not replaced")
	}
	plan, err := capture.NewPlan(clockmovie.Config())
	if err != nil {
		return err
	}
	if err := recording.ExportMovie(context.Background(), path, plan, clockmovie.Counter{}, nil); err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	stats, err := verifyClock(nil, playerStats{OS: runtime.GOOS, Arch: runtime.GOARCH}, b)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Locales   []localizedRun
		Recording json.RawMessage
	}{runs, stats})
}
