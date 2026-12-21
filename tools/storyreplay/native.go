//go:build !js

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"aego/runtime/player"
	"aego/tests/storyreplay"
)

func yieldFrame() {}

func run() {
	dir := flag.String("data", "", "path to the exported data directory")
	tape := flag.String("trace", "", "reference trace from TestDialogueAirlockRecording")
	flag.Parse()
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
				result, err := play(player.Config{Data: *dir, Hidden: true}, request{trace, fps, lang, sound})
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
