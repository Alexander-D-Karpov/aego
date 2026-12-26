package integration

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/tests/storyreplay"
)

func TestLastSignalCrew(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		for _, route := range storyreplay.Routes {
			t.Run(lang+"/"+route, func(t *testing.T) {
				isolatedReadingProfile(t)
				input := new(storyreplay.CrewInput)
				app, _ := openExample(t, "last-signal", input)
				s := storyreplay.Session{Engine: app.Engine, Scene: app.Scene, Scripts: app.Scripts, Step: func() bool { return app.Engine.Step(app.Driver()) }}
				result, err := s.Crew(input, app.Loader, lang, route)
				if err != nil {
					t.Fatalf("%v (%+v)", err, result)
				}
				b, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("crew %s", b)
			})
		}
	}
}
