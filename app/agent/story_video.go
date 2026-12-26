package agent

import (
	"context"
	"fmt"
	"strconv"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/format/matroska"
)

type clipProbe struct {
	interfaceSource
	Bytes                   int64  `json:"bytes"`
	Video                   string `json:"video"`
	Audio                   string `json:"audio"`
	Format                  matroska.Format
	Frames, Poster          int
	InNS, OutNS, DurationNS string
	Samples                 int64
	Loop, Scanned           bool
	PageBytes               int
}

func (s *Session) storyVideo(a Args) (*Output, error) {
	budget, err := a.Int("budget", 0)
	if err != nil || a.Has("budget") && budget < 1 {
		return nil, fmt.Errorf("expected a positive byte budget")
	}
	id, err := s.asset(a.Str("file"))
	if err != nil {
		return nil, err
	}
	e, ok := s.Pipeline.Entry(id)
	if !ok || e.Missing || e.Kind != asset.ArtVideo || e.Error != "" {
		if ok && e.Error != "" {
			return nil, fmt.Errorf("%s: %s", e.Source, e.Error)
		}
		return nil, fmt.Errorf("expected a prepared video asset")
	}
	l := loader.New(nil, nil, nil)
	defer l.Close()
	if err = l.Mount(s.Pipeline.Index(), s.Pipeline.Artifacts()); err != nil {
		return nil, err
	}
	src, err := l.Video(id)
	if err != nil {
		return nil, err
	}
	var total int64
	for _, a := range e.Artifacts {
		total += a.Size
	}
	if budget > 0 && total > int64(budget) {
		return nil, fmt.Errorf("%s needs %d bytes, budget %d", e.Source, total, budget)
	}
	ctx := context.Background()
	clip, closer, err := src.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer closer.Close()
	if _, err = src.Poster(ctx); err != nil {
		return nil, err
	}
	if a.Bool("scan") {
		if src.Size() > 16<<20 {
			return nil, fmt.Errorf("full header scan limited to 16 MiB per call")
		}
		if err = clip.CheckPictures(); err != nil {
			return nil, err
		}
	}
	index, _ := e.Artifact(asset.ArtVideo)
	v := clipProbe{interfaceSource: interfaceSource{Path: e.Source, Asset: id.String(), Origin: "prepared", Revision: index.Hash}, Bytes: total, Video: "MJPEG", Audio: "none", Format: clip.Format(), Frames: clip.Frames(), Samples: clip.Samples(), InNS: strconv.FormatInt(clip.In, 10), OutNS: strconv.FormatInt(clip.Out, 10), DurationNS: strconv.FormatInt(clip.Duration(), 10), Poster: clip.Poster, Loop: clip.Loop, Scanned: a.Bool("scan"), PageBytes: matroska.PageBytes}
	if v.Format.Channels != 0 {
		v.Audio = "PCM16LE"
	}
	return &Output{Value: v}, nil
}
