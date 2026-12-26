// Package video prepares independently addressable Matroska media pages and a seek index.
package video

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/matroska"
)

type Importer struct{}

func (Importer) ID() string                  { return string(asset.ArtVideo) }
func (Importer) Version() int                { return 1 }
func (Importer) Extensions() []string        { return []string{".mkv"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) ImportErrorCode() string     { return asset.CodeVideo }

func (Importer) Import(c *pipeline.ImportContext) (*pipeline.Result, error) {
	if len(c.Source) > matroska.MaxSourceBytes {
		return nil, fmt.Errorf("%s: video exceeds %d MiB", c.Path, matroska.MaxSourceBytes>>20)
	}
	m, err := matroska.Open(bytes.NewReader(c.Source), int64(len(c.Source)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Path, err)
	}
	if err := m.CheckPictures(); err != nil {
		return nil, fmt.Errorf("%s: invalid JPEG: %w", c.Path, err)
	}
	clip := matroska.Clip{Movie: m, Out: m.Duration()}
	if c.Meta != nil {
		s := c.Meta.Settings
		for _, k := range []string{"inNS", "outNS", "poster"} {
			if v, ok := s[k]; ok && v.Kind != aetext.VInt {
				return nil, fmt.Errorf("%s: %s must be an integer", c.Path, k)
			}
		}
		if v, ok := s["loop"]; ok && v.Kind != aetext.VBool {
			return nil, fmt.Errorf("%s: loop must be a boolean", c.Path)
		}
		clip.In = s["inNS"].Int
		if out, ok := s["outNS"]; ok {
			clip.Out = out.Int
		}
		poster := s["poster"].Int
		if poster < 0 || poster >= int64(m.Frames()) {
			return nil, fmt.Errorf("%s: poster frame is outside the video", c.Path)
		}
		clip.Poster = int(poster)
		clip.Loop = s.Bool("loop", false)
	}
	index, err := clip.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("%s: invalid In or Out: %w", c.Path, err)
	}
	img, err := m.Decode(clip.Poster)
	if err != nil {
		return nil, fmt.Errorf("%s: cannot decode poster: %w", c.Path, err)
	}
	poster, err := thumbnail(img)
	if err != nil {
		return nil, err
	}
	out := &pipeline.Result{Kind: asset.ArtVideo, Artifacts: []pipeline.Produced{
		{Kind: asset.ArtVideo, Data: index},
		{Kind: asset.ArtVideoPoster, Data: poster},
	}}
	for offset := 0; offset < len(c.Source); offset += matroska.PageBytes {
		end := min(offset+matroska.PageBytes, len(c.Source))
		name := fmt.Sprintf("%s.%06d.aevp", c.ID, offset/matroska.PageBytes)
		out.Artifacts = append(out.Artifacts, pipeline.Produced{Kind: asset.ArtVideoPage, Name: name, Data: c.Source[offset:end:end]})
	}
	return out, nil
}

func thumbnail(src image.Image) ([]byte, error) {
	box := src.Bounds()
	shrink := (max(box.Dx(), box.Dy()) + 319) / 320
	dst := image.NewRGBA(image.Rect(0, 0, max(1, box.Dx()/shrink), max(1, box.Dy()/shrink)))
	for y := 0; y < dst.Rect.Dy(); y++ {
		for x := 0; x < dst.Rect.Dx(); x++ {
			dst.Set(x, y, src.At(box.Min.X+x*shrink, box.Min.Y+y*shrink))
		}
	}
	var b bytes.Buffer
	err := jpeg.Encode(&b, dst, &jpeg.Options{Quality: 85})
	return b.Bytes(), err
}
