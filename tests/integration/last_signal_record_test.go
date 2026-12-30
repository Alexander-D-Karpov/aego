package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"go.akarpov.ru/aego/tests/storyreplay"
)

func TestDialogueAirlockRecording(t *testing.T) {
	checkAirlockRecording(t, false)
}

func TestDialogueSealedRecording(t *testing.T) {
	checkAirlockRecording(t, true)
}

func checkAirlockRecording(t *testing.T, seal bool) {
	t.Helper()
	var ref *storyreplay.Trace
	run := func(t *testing.T, fps int, language string, sound bool) *storyreplay.Observation {
		t.Helper()
		isolatedReadingProfile(t)
		app := openAtFrameRate(t, copyExample(t, "last-signal"), fps)
		s := storyreplay.Session{Seal: seal, Engine: app.Engine, Scene: app.Scene, Scripts: app.Scripts, Step: func() bool { return app.Engine.Step(app.Driver()) }}
		out, err := s.Run(fps, language, sound, ref)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if !t.Run("record", func(t *testing.T) {
		ref = &run(t, 60, "en", true).Trace
		path, actions := "../storyreplay/testdata/airlock.aeinput", 10
		if seal {
			path, actions = "../../examples/last-signal/tests/scenarios/sealed.aeinput", 9
		}
		if len(ref.Commands) != actions || len(ref.Marks) != actions+1 {
			t.Fatalf("got %d commands and %d checkpoints", len(ref.Commands), len(ref.Marks))
		}
		tape, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// Waiting for streamed data can add render frames without moving simulation ticks.
		commands := func(data []byte) []byte {
			_, suffix, ok := bytes.Cut(data, []byte("\nframes "))
			_, events, end := bytes.Cut(suffix, []byte("\n"))
			if !ok || !end || len(events) == 0 {
				t.Fatal("missing command track")
			}
			return events
		}
		if !bytes.Equal(commands(ref.Tape), commands(tape)) {
			t.Fatal("live actions differ from the reference recording")
		}
		ref.Tape = tape
		if path := os.Getenv("AEGO_STORY_TAPE"); path != "" && !seal {
			b, err := json.Marshal(ref)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(path, b, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}) {
		return
	}
	if ref == nil {
		t.Fatal("include the record subtest before selecting replays")
	}
	for _, fps := range []int{30, 60, 144} {
		for _, language := range []string{"en", "ru"} {
			for _, sound := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%s/audio=%t", fps, language, sound), func(t *testing.T) {
					out := run(t, fps, language, sound)
					out.Trace.Tape = nil
					metrics, err := json.Marshal(out)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("replay %s", metrics)
				})
			}
		}
	}
}
