package story

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
)

func TestLessonExports(t *testing.T) {
	s := fixture(t)
	for _, name := range []string{"dialogue", "line", "sequence", "mix", "music", "video", "record"} {
		t.Run(name, func(t *testing.T) {
			c := settings{Lesson: name, Language: "ru", MS: 1200, Powered: true, Answer: "release", Speed: 24, Take: "studio", Emotion: "relief", Marker: 4800, End: 1400, Listener: 3, Send: 75, Snapshot: true, Section: "alarm", Bar: true, Stem: true, HUD: true}
			data, err := s.export(c, false)
			if err != nil {
				t.Fatal(err)
			}
			scene, err := s.export(c, true)
			if err != nil {
				t.Fatal(err)
			}
			again, err := openSource(data)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(scene, again.files[scenePath]) || bytes.Equal(scene, s.files[scenePath]) {
				t.Fatal("scene mismatch")
			}
			changed := map[string]string{"line": linePath, "sequence": filmPath, "mix": "project.aego", "music": scorePath, "video": "assets/archive.ru.mkv.meta", "record": "assets/archive.ru.mkv.meta"}[name]
			if changed != "" && bytes.Equal(s.files[changed], again.files[changed]) {
				t.Fatal(changed, "unchanged")
			}
			if _, err := sequence.Parse(again.files[filmPath], filmPath); err != nil {
				t.Fatal(err)
			}
			d, err := dialogue.Parse(again.files[linePath], linePath)
			if err != nil {
				t.Fatal(err)
			}
			if name == "line" {
				v, ok := d.Graph().ActiveTake("power", "ru")
				if !ok || v.ID != "studio" {
					t.Fatal(v)
				}
			}
		})
	}
}
