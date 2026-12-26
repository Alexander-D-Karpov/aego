package story

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
)

const sampleRate = 48000

func (s *source) picture(language string, ms int, out *result) error {
	movie := s.movies[language]
	if movie == nil {
		return errors.New("missing localized recording")
	}
	i := movie.FrameAt(min(int64(ms)*1e6, movie.Duration()-1))
	img, err := movie.Decode(i)
	if err != nil {
		return err
	}
	rect := img.Bounds()
	frame := image.NewRGBA(rect)
	draw.Draw(frame, rect, img, rect.Min, draw.Src)
	out.PTS = movie.PTS(i)
	out.Width, out.Height = rect.Dx(), rect.Dy()
	out.Picture = frame.Pix
	out.Backend = "Go · Matroska / MJPEG"
	out.Locale = language
	return nil
}

func (s *source) video(c settings) (result, error) {
	m := s.movies[c.Language]
	out := result{Duration: m.Duration() / 1e6}
	if err := s.picture(c.Language, c.MS, &out); err != nil {
		return out, err
	}
	if c.Lesson == "record" && c.HUD {
		hud(out.image(), out.PTS, m.Duration())
	}
	if c.Lesson == "video" && c.Subtitles {
		out.Cue = "LogEntry · radio.storm"
		out.Text = s.translate("radio.storm", c.Language, nil)
	}
	return out, nil
}

func (out *result) image() *image.RGBA {
	return &image.RGBA{Pix: out.Picture, Stride: 4 * out.Width, Rect: image.Rect(0, 0, out.Width, out.Height)}
}
func hud(frame *image.RGBA, pts, total int64) {
	fill := func(r image.Rectangle, ink color.RGBA) {
		draw.Draw(frame, r, image.NewUniform(ink), image.Point{}, draw.Src)
	}
	fill(image.Rect(10, 9, 121, 27), color.RGBA{8, 22, 31, 255})
	fill(image.Rect(16, 14, 24, 22), color.RGBA{250, 104, 62, 255})
	fill(image.Rect(30, 16, 114, 20), color.RGBA{47, 81, 97, 255})
	fill(image.Rect(30, 16, 30+int(84*pts/total), 20), color.RGBA{75, 226, 201, 255})
}
func (s *source) audioTrack(c settings) ([]byte, error) {
	if c.Mute {
		return nil, nil
	}
	if c.Lesson == "line" {
		return s.files["assets/voice/power."+c.Language+"."+c.Take+".wav"], nil
	}
	m := s.movies[c.Language]
	var b bytes.Buffer
	w, err := wav.NewPCM16(&b, sampleRate, 1, m.Samples())
	if err != nil {
		return nil, err
	}
	pcm := make([]int16, m.Samples())
	if _, err = m.ReadPCM(pcm, 0); err != nil {
		return nil, err
	}
	if err = w.WriteFrames(pcm); err != nil {
		return nil, err
	}
	if err = w.Finish(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
func (s *source) png(c settings) ([]byte, error) {
	out, err := s.video(c)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err = png.Encode(&b, out.image()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Encode one frame per browser turn so a cancelled recording cannot publish partial data.
type capture struct {
	movie     *matroska.Movie
	buffer    *matroska.Buffer
	writer    *matroska.Writer
	index     int
	hud, mute bool
}

func (s *source) record(c settings) (*capture, error) {
	m := s.movies[c.Language]
	f := m.Format()
	if f.Rate != sampleRate || f.Channels != 1 || m.Samples() != 3*sampleRate || m.Frames() != 72 {
		return nil, errors.New("unexpected station track")
	}
	if c.Mute {
		f.Rate = 0
		f.Channels = 0
	}
	b := matroska.NewBuffer(8 << 20)
	w, err := matroska.NewWriter(b, f)
	if err != nil {
		return nil, err
	}
	return &capture{movie: m, buffer: b, writer: w, hud: c.HUD, mute: c.Mute}, nil
}
func (x *capture) step() (result, error) {
	i, m := x.index, x.movie
	if i >= m.Frames() {
		return result{}, errors.New("recording is finished")
	}
	img, err := m.Decode(i)
	if err != nil {
		return result{}, err
	}
	frame := image.NewRGBA(img.Bounds())
	draw.Draw(frame, frame.Bounds(), img, img.Bounds().Min, draw.Src)
	if x.hud {
		hud(frame, m.PTS(i), m.Duration())
	}
	if err = x.writer.Frame(m.PTS(i), frame); err != nil {
		return result{}, err
	}
	if !x.mute {
		var pcm [sampleRate / 24]int16
		if _, err = m.ReadPCM(pcm[:], int64(i*len(pcm))); err != nil {
			return result{}, err
		}
		if err = x.writer.Audio(pcm[:]); err != nil {
			return result{}, err
		}
	}
	x.index++
	out := result{Picture: frame.Pix, Width: frame.Rect.Dx(), Height: frame.Rect.Dy(), PTS: m.PTS(i), Duration: m.Duration() / 1e6, Backend: "Go · Matroska / MJPEG"}
	if x.index == m.Frames() {
		if err = x.writer.Close(m.Duration()); err != nil {
			return result{}, err
		}
		out.Download = x.buffer.Bytes()
	}
	return out, nil
}
