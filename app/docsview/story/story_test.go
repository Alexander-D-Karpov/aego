package story

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"testing"

	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
)

func fixture(t *testing.T) *source {
	t.Helper()
	root := os.DirFS("../../../examples/last-signal")
	files := map[string][]byte{}
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[name], err = fs.ReadFile(root, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	err = z.Close()
	blob := buf.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	s, err := openSource(blob)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestStory(t *testing.T) {
	s := fixture(t)
	t.Run("answer", func(t *testing.T) {
		c := settings{Language: "en"}
		a, err := s.talk(c)
		if err != nil || len(a.Choices) != 4 || a.Choices[0].Enabled || a.Choices[0].Reason == "" {
			t.Fatal(a, err)
		}
		c.Powered = true
		c.Asked = true
		c.Answer = "release"
		c.Language = "ru"
		b, err := s.talk(c)
		if err != nil || b.Text != s.translate("radio.opening", "ru", nil) || b.Text == "radio.opening" || a.Choices[0].Text == b.Choices[0].Text || b.Route == a.Route {
			t.Fatal(b, err)
		}
	})
	t.Run("line", func(t *testing.T) {
		for _, lang := range []string{"en", "ru"} {
			c := settings{Lesson: "line", Language: lang, Speed: 22, MS: 900, Emotion: "relief", Take: "studio"}
			r, err := s.line(c)
			if err != nil || r.Take != "studio" || r.Highlight == "" || r.Cue == "" || r.Sprite != "relief" {
				t.Fatal(r, err)
			}
			c.MS = 1700
			c.Take = "radio"
			r, err = s.line(c)
			if err != nil || r.Take != "radio" || r.Sprite != "neutral" {
				t.Fatal(r, err)
			}
		}
	})
	t.Run("direct", func(t *testing.T) {
		for _, at := range []int{4999, 5000, 5001, 8000} {
			out, err := s.direct(settings{Language: "ru", Marker: 5000, End: 1600, MS: at, Skip: true})
			if err != nil || out.Coins != 12 || out.Rewards != 1 || (out.Before == 1) != (at >= 5000) {
				t.Fatal(at, err, out.Route, out.Before, out.Rewards)
			}
		}
	})
	t.Run("capture", func(t *testing.T) {
		var old []byte
		for _, hud := range []bool{true, false} {
			c := settings{Lesson: "record", Language: "en", MS: 1480, HUD: hud, Mute: !hud}
			track, err := s.audioTrack(c)
			if err != nil || c.Mute != (len(track) == 0) {
				t.Fatal("recording audio", err, len(track))
			}
			if !c.Mute {
				dec, err := wav.Open(bytes.NewReader(track))
				if err != nil {
					t.Fatal(err)
				}
				info := dec.Info()
				if err := dec.Close(); err != nil || info.Frames != s.movies[c.Language].Samples() || info.Channels != 1 || info.SampleRate != sampleRate {
					t.Fatal("video audio length or format", info, err)
				}
			}
			snap, err := s.png(c)
			if err != nil || bytes.Equal(snap, old) {
				t.Fatal(err)
			}
			old = snap
			x, err := s.record(c)
			if err != nil {
				t.Fatal(err)
			}
			for i := range 72 {
				out, err := x.step()
				if err != nil {
					t.Fatal(i, err)
				}
				if i != 71 {
					if len(out.Download) != 0 {
						t.Fatal("partial movie")
					}
					continue
				}
				m, err := matroska.Open(bytes.NewReader(out.Download), int64(len(out.Download)))
				if err != nil || m.Frames() != 72 || (m.Samples() == 144000) != hud {
					t.Fatal(err)
				}
			}
		}
	})
}
