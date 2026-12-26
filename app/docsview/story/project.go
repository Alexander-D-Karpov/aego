// Package story runs the documentation lessons against the downloadable Last Signal project.
package story

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/app/docsview/tryzip"
	a "go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/matroska"
)

const (
	scenePath  = "scenes/main.aescene"
	storyPath  = "assets/relays.aedialogue"
	linePath   = "assets/operator.aedialogue"
	filmPath   = "assets/airlock.aesequence"
	scorePath  = "assets/music/station.aedata"
	maxArchive = 32 << 20
)

type source struct {
	archive *tryzip.Archive
	files   map[string][]byte
	text    *locales.Prepared
	story   *dialogue.Graph
	movies  map[string]*matroska.Movie
}

func openSource(blob []byte) (*source, error) {
	if len(blob) > maxArchive {
		return nil, errors.New("story archive too large")
	}
	archive, err := tryzip.Open(blob)
	if err != nil {
		return nil, err
	}
	files := archive.Files()
	s := &source{archive: archive, files: files, movies: map[string]*matroska.Movie{}}
	for _, name := range []string{scenePath, storyPath, linePath, filmPath, scorePath, "assets/mira.png", "project.aego"} {
		if len(files[name]) == 0 {
			return nil, fmt.Errorf("missing %s", name)
		}
	}
	table, err := locales.Parse(files["assets/radio.aeloc"])
	if err != nil {
		return nil, err
	}
	s.text = table
	doc, err := dialogue.Parse(files[storyPath], storyPath)
	if err != nil {
		return nil, err
	}
	s.story = doc.Graph()
	for _, language := range []string{"en", "ru"} {
		raw := files["assets/archive."+language+".mkv"]
		m, err := matroska.Open(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, err
		}
		s.movies[language] = m
	}
	return s, nil
}
func (s *source) translate(key, language string, ops *[]locales.Command) string {
	i, ok := s.text.Keys[key]
	if !ok {
		return key
	}
	form := s.text.Entries[i].Translations[language].Forms["other"]
	line, err := s.text.Patterns[form].Present(language, nil, locales.Pseudo{}, nil, ops)
	if err != nil {
		return key
	}
	return line
}
func byID(root *a.Node, id string) *a.Node {
	for _, b := range root.Blocks {
		v, _ := b.Attr("id")
		if v.Str == id {
			return b
		}
	}
	return nil
}

type settings struct {
	Lesson, Language, Answer, Emotion, Take, Section                string
	Powered, Asked, Mute, Skip, Snapshot, Stem, Bar, Subtitles, HUD bool
	Speed, MS, Marker, End, Listener, Send                          int
}
type choice struct {
	ID, Text, Reason string
	Enabled          bool
}
type result struct {
	Text, Highlight, Rest, Route, Sprite, Cue, Locale, Take, Shot, Backend, Zone, Section string
	Choices                                                                               []choice
	Coins, Rewards, Before                                                                int64
	Angle, Peak, RMS, Gain, Wet                                                           float32
	PTS, Duration                                                                         int64
	Transition, Frame                                                                     uint64
	Picture, Sound, Download                                                              []byte `json:"-"`
	Width, Height                                                                         int
}

func (c settings) check() error {
	if c.Language != "en" && c.Language != "ru" || c.MS < 0 || c.MS > 8000 {
		return errors.New("invalid language or position")
	}
	switch c.Lesson {
	case "dialogue", "video", "record":
	case "line":
		if c.Speed < 5 || c.Speed > 90 || !slices.Contains([]string{"concern", "relief", "neutral"}, c.Emotion) || c.Take != "radio" && c.Take != "studio" {
			return errors.New("invalid voice settings")
		}
	case "sequence":
		if c.Marker < 3000 || c.Marker > 6800 || c.End < 800 || c.End > 2400 {
			return errors.New("invalid sequence trim")
		}
	case "mix":
		if c.Listener < -8 || c.Listener > 8 || c.Send < 0 || c.Send > 100 {
			return errors.New("invalid mixer settings")
		}
	case "music":
		if !slices.Contains([]string{"watch", "alarm", "calm"}, c.Section) {
			return errors.New("unknown section")
		}
	default:
		return errors.New("unknown lesson")
	}
	return nil
}
