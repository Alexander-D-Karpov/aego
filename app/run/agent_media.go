package run

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strconv"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/render/recording"
)

// A single movie is streamed to disk. The encoder rewrites a few header bytes at close.
type clipWriter struct {
	*os.File
	left int64
}

func (w *clipWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.left {
		return 0, errors.New("movie exceeds 512 MiB")
	}
	n, err := w.File.Write(data)
	w.left -= int64(n)
	return n, err
}

type runClip struct {
	file    *os.File
	pending string
	root    *os.Root
	movie   *matroska.Writer
	image   *image.RGBA
	report  agent.RunClip
}

func (c *runClip) frame(root string, img *image.RGBA, frame int) error {
	return c.write(root, img, frame, 0, nil)
}

func (c *runClip) write(root string, img *image.RGBA, frame, rate int, pcm []int16) error {
	if img == nil || img.Bounds().Empty() || img.Stride != 4*img.Rect.Dx() {
		return errors.New("missing or padded capture image")
	}
	if c.file == nil {
		var err error
		c.root, err = os.OpenRoot(root)
		if err != nil {
			return err
		}
		if err = c.root.MkdirAll(filepath.FromSlash(runsDir), 0700); err != nil {
			return err
		}
		name := runsDir + "/" + ids.NewNodeID().String() + ".mkv"
		tmp := filepath.FromSlash(name + ".part")
		c.file, err = c.root.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		c.pending = tmp
		c.report = agent.RunClip{Path: name, First: frame, Width: 640, Height: 360}
		format := matroska.Format{Width: c.report.Width, Height: c.report.Height}
		if rate > 0 {
			format.Rate, format.Channels = rate, 2
		}
		c.movie, err = matroska.NewWriter(&clipWriter{File: c.file, left: 512 << 20}, format)
		if err != nil {
			return err
		}
		c.image = image.NewRGBA(image.Rect(0, 0, c.report.Width, c.report.Height))
	}
	recording.Fit(c.image, img.Pix, img.Rect.Dx(), img.Rect.Dy(), false)
	if err := c.movie.Frame(int64(c.report.Frames)*matroska.Second/60, c.image); err != nil {
		return err
	}
	if len(pcm) > 0 {
		if err := c.movie.Audio(pcm); err != nil {
			return err
		}
	}
	c.report.Frames++
	return nil
}

func (c *runClip) finish() (*agent.RunClip, error) {
	if c.movie == nil || c.file == nil {
		return nil, errors.New("no frames captured")
	}
	if err := c.movie.Close(int64(c.report.Frames) * matroska.Second / 60); err != nil {
		return nil, err
	}
	if err := c.file.Close(); err != nil {
		return nil, err
	}
	c.file = nil
	if err := c.root.Rename(c.pending, filepath.FromSlash(c.report.Path)); err != nil {
		return nil, err
	}
	c.pending = ""
	return &c.report, nil
}

func (c *runClip) abort() {
	if c.root == nil {
		return
	}
	if c.file != nil {
		c.file.Close()
	}
	if c.pending != "" {
		c.root.Remove(c.pending)
	}
	c.root.Close()
}

func mediaReport(a *App) (json.RawMessage, error) {
	type bus struct {
		Name, Route     string
		Gain, WorldGain float32
		Mute, Solo      bool
		LastBlock       mix.BusStats
	}
	type musicQueue struct {
		Section, Next, Message, Boundary string
		Waiting                          bool
	}
	var out struct {
		Mixer bool
		Buses []bus
		Music musicQueue
	}
	if m := audio.ModuleOf(a.Engine); m != nil {
		service := audio.Of(a.Engine.MainWorld())
		if service != nil {
			state := service.InspectMusic()
			out.Music = musicQueue{state.Section, state.Next, state.Message, strconv.FormatUint(state.Boundary, 10), state.Waiting}
		}
		if mx := m.Mixer(); mx != nil {
			out.Mixer = true
			for i := range mx.BusCount() {
				id := audio.Bus(i)
				out.Buses = append(out.Buses, bus{m.BusName(i), m.RouteLabel(i), m.BusVolume(id), service.WorldBusGain(id), m.BusMuted(id), m.BusSolo(id), mx.Stats(i)})
			}
		}
	}
	return json.Marshal(out)
}
