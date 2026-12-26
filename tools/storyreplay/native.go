//go:build !js

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/tests/storyreplay"
)

func yieldFrame() {}

var moviePath = flag.String("movie", "", "new movie path for the offline counter and stereo test")

func publishMovie(data []byte) error {
	file, err := os.OpenFile(*moviePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(*moviePath)
	}
	return err
}

func run() {
	dir := flag.String("data", "", "path to the exported data directory")
	tape := flag.String("trace", "", "reference trace from TestDialogueAirlockRecording")
	crew := flag.Bool("crew", false, "run all two-player routes using emulated inputs")
	portable := flag.Bool("portable", false, "decode both localized takes and check a saved movie without a graphics device")
	flag.Parse()
	if *portable {
		if *moviePath == "" || *dir == "" {
			fatal(fmt.Errorf("portable playback requires -movie and -data"))
		}
		if err := portableMedia(*dir, *moviePath); err != nil {
			fatal(err)
		}
		return
	}
	if *moviePath != "" {
		result, err := play(player.Config{Data: *dir, Hidden: true}, request{Language: "en", Audio: true, FPS: 30, Movie: true})
		if err != nil {
			fatal(err)
		}
		fmt.Println(string(result))
		return
	}
	if *crew {
		for _, lang := range []string{"en", "ru"} {
			for _, route := range storyreplay.Routes {
				result, err := play(player.Config{Data: *dir, Hidden: true}, request{Route: route, Language: lang, FPS: 60, Audio: true})
				if err != nil {
					fatal(err)
				}
				fmt.Println(string(result))
			}
		}
		return
	}
	ref, err := os.ReadFile(*tape)
	if err != nil {
		fatal(err)
	}
	var trace storyreplay.Trace
	if err := json.Unmarshal(ref, &trace); err != nil {
		fatal(err)
	}
	for _, fps := range []int{30, 60, 144} {
		for _, lang := range []string{"en", "ru"} {
			for _, sound := range []bool{true, false} {
				result, err := play(player.Config{Data: *dir, Hidden: true}, request{Trace: trace, FPS: fps, Language: lang, Audio: sound})
				if err != nil {
					fatal(fmt.Errorf("%d/%s/audio=%t: %w", fps, lang, sound, err))
				}
				fmt.Println(string(result))
			}
		}
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
