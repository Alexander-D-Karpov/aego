package recording

import (
	"context"
	"errors"
	"image"
	"io"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
)

var (
	ErrEmpty   = errors.New("recording: stopped before the first picture")
	ErrStopped = errors.New("recording: stopped")
	ErrClock   = errors.New("recording: non-monotonic capture time")
)

// AudioFeed provides stereo output after all user gains, once per audio interval.
type AudioFeed interface {
	SampleRate() int
	Discard(int64)
	Read([]float32) int
	Stop()
}

type Status struct {
	LastEncode                            time.Duration
	TotalEncode, MaxEncode                time.Duration
	TotalReadback, MaxReadback            time.Duration
	Duration                              time.Duration
	Frames, Dropped, SilentSamples, Bytes int64
	Queued, Peak                          int
	Paused, Stopping, Done                bool
	Err                                   error
}

type picture struct {
	image   *image.RGBA
	encoded matroska.EncodedPicture
	ready   chan error
	elapsed time.Duration
}

type packet struct {
	img   *picture
	pts   int64
	pcm   []int16
	first int64
}

// Live accepts commands from the render thread. Only Cancel and Done may be used from other threads.
type Live struct {
	ctx                        context.Context
	cancel                     context.CancelFunc
	plan                       capture.Plan
	since                      func(time.Time) time.Duration
	input                      AudioFeed
	now, timePaused, started   time.Duration
	paused, closing            bool
	count, peak                int
	lastPTS                    int64
	next                       int64
	missing, skipped           int64
	queue                      chan packet
	pictures                   chan *picture
	jobs                       chan *picture
	buffers                    chan []int16
	scratch                    []float32
	samples, wall              int64
	tail, tailMissing          int64
	finished                   chan struct{}
	written, size, lastEncode  atomic.Int64
	totalEncode, maxEncode     atomic.Int64
	totalReadback, maxReadback time.Duration
	final                      error
}

type bufferedMix interface {
	AudioFeed
	ReadyPCM(int) bool
}

type destination func(context.Context, func(io.WriteSeeker) error) error

// Start writes to caller-owned staging storage. The caller must discard it on failure or cancellation.
func Start(ctx context.Context, dst io.WriteSeeker, cfg capture.Config, feed AudioFeed, now time.Duration) (*Live, error) {
	if dst == nil {
		return nil, capture.ErrFormat
	}
	return start(ctx, func(_ context.Context, encode func(io.WriteSeeker) error) error { return encode(dst) }, cfg, feed, now)
}

const audioBlock = 2048
const audioBuffers = 32
const frameBuffers = 3

func start(ctx context.Context, dst destination, cfg capture.Config, feed AudioFeed, now time.Duration) (*Live, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := capture.NewPlan(cfg)
	if err != nil {
		return nil, err
	}
	f := cfg.Format
	if now < 0 || now > time.Duration(math.MaxInt64)-24*time.Hour || cfg.In != 0 || f.Channels == 1 || feed != nil && (f.Channels != 2 || feed.SampleRate() != f.Rate) {
		return nil, capture.ErrFormat
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &Live{ctx: ctx, cancel: cancel, plan: p, since: time.Since, input: feed, started: now, now: now, lastPTS: -1, finished: make(chan struct{}),
		queue: make(chan packet, audioBuffers+frameBuffers), pictures: make(chan *picture, frameBuffers), jobs: make(chan *picture, frameBuffers)}
	for range frameBuffers {
		r.pictures <- &picture{image: image.NewRGBA(image.Rect(0, 0, f.Width, f.Height)), ready: make(chan error, 1)}
	}
	if feed != nil {
		r.scratch = make([]float32, 2*audioBlock)
		r.buffers = make(chan []int16, audioBuffers)
		for range audioBuffers {
			r.buffers <- make([]int16, 2*audioBlock)
		}
	}
	go func() {
		defer close(r.finished)
		// A packet retains its slot until the ordered writer consumes the JPEG.
		var workers sync.WaitGroup
		for range min(2, runtime.GOMAXPROCS(0)) {
			workers.Go(func() {
				for {
					select {
					case <-ctx.Done():
						return
					case p := <-r.jobs:
						started := time.Now()
						err := p.encoded.Encode(p.image)
						p.elapsed = r.since(started)
						p.ready <- err
					}
				}
			})
		}
		r.final = dst(ctx, r.encode)
		cancel()
		workers.Wait()
		if r.input != nil {
			r.input.Stop()
		}
	}()
	return r, nil
}

func (r *Live) Done() <-chan struct{} { return r.finished }
func (r *Live) Cancel()               { r.cancel() }

func (r *Live) duration() time.Duration {
	return min(r.now-r.started-r.timePaused, time.Duration(r.plan.DurationNS()))
}

func (r *Live) Status() Status {
	st := Status{Duration: r.duration(), Paused: r.paused, Stopping: r.closing, Frames: r.written.Load(), Bytes: r.size.Load(), Queued: len(r.queue), Peak: r.peak, Dropped: r.skipped, SilentSamples: r.missing}
	select {
	case <-r.finished:
		st.Done = true
		st.SilentSamples += r.tailMissing
		st.Err = r.final
		st.Bytes = r.size.Load()
		st.Frames = r.written.Load()
	default:
	}
	st.TotalReadback, st.MaxReadback = r.totalReadback, r.maxReadback
	st.LastEncode = time.Duration(r.lastEncode.Load())
	st.TotalEncode, st.MaxEncode = time.Duration(r.totalEncode.Load()), time.Duration(r.maxEncode.Load())
	return st
}

func (r *Live) enqueue(b packet) {
	r.queue <- b
	r.peak = max(r.peak, len(r.queue))
}

func (r *Live) tick(now time.Duration, flush, stop bool) error {
	if r.closing {
		return ErrStopped
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if now < r.now || now-r.now > 24*time.Hour {
		return ErrClock
	}
	if r.paused {
		r.timePaused += now - r.now
	}
	r.now = now
	limit := r.duration() >= time.Duration(r.plan.DurationNS())
	if _, buffered := r.input.(bufferedMix); buffered && !r.paused && (limit || stop) {
		r.sound(false)
		total, _ := media.Rescale(int64(r.duration()), int64(r.plan.Config().Format.Rate), 1e9)
		r.tail = total - r.samples
	} else {
		r.sound(flush || limit)
	}
	if limit {
		r.end()
		return ErrStopped
	}
	return nil
}

func (r *Live) Pause(now time.Duration, paused bool) error {
	if err := r.tick(now, paused != r.paused, false); err != nil {
		return err
	}
	r.paused = paused
	return nil
}

// A stall can extend all the way to Stop without another call to Capture.
func (r *Live) end() {
	last := int64(r.duration())
	fps := r.plan.Config().FPS
	n, _ := media.Rescale(last, int64(fps.Num), 1e9*int64(fps.Den))
	if r.frameTime(n) < last {
		n++
	}
	r.skipped += max(0, min(n, int64(r.plan.Frames()))-int64(r.count))
	r.closing = true
	close(r.queue)
}

func (r *Live) Stop(now time.Duration) error {
	if r.closing {
		return nil
	}
	if err := r.tick(now, true, true); err != nil {
		if err == ErrStopped {
			return nil
		}
		return err
	}
	r.end()
	return nil
}

func (r *Live) frameTime(n int64) int64 {
	fps := r.plan.Config().FPS
	v, _ := media.Rescale(n, 1e9*int64(fps.Den), int64(fps.Num))
	return v
}

// Capture calls draw only for a scheduled frame with a free buffer. The destination size is fixed until Stop.
func (r *Live) Capture(now time.Duration, draw func(*image.RGBA) error) error {
	if draw == nil {
		return capture.ErrFormat
	}
	if err := r.tick(now, false, false); err != nil {
		return err
	}
	if r.paused {
		return nil
	}
	elapsed := int64(r.duration())
	if elapsed < r.next {
		return nil
	}
	cfg := r.plan.Config()
	k, _ := media.Rescale(elapsed, int64(cfg.FPS.Num), 1e9*int64(cfg.FPS.Den))
	if r.frameTime(k) > elapsed {
		k--
	}
	if int(k) < r.count {
		return nil
	}
	r.skipped += k - int64(r.count)
	r.count = int(k) + 1
	r.next = r.frameTime(k + 1)
	select {
	case picture := <-r.pictures:
		started := time.Now()
		if err := draw(picture.image); err != nil {
			r.pictures <- picture
			r.Cancel()
			return err
		}
		elapsed := r.since(started)
		r.totalReadback += elapsed
		r.maxReadback = max(r.maxReadback, elapsed)
		pts := r.frameTime(k)
		if r.lastPTS < 0 {
			pts = 0
		}
		r.lastPTS = pts
		r.jobs <- picture
		r.enqueue(packet{img: picture, pts: pts})
	default:
		r.skipped++
	}
	return nil
}

func (r *Live) sound(flush bool) {
	rate := r.plan.Config().Format.Rate
	if rate == 0 {
		return
	}
	total, _ := media.Rescale(int64(r.duration()), int64(rate), 1e9)
	wall, _ := media.Rescale(int64(r.now-r.started), int64(rate), 1e9)
	count := total - r.samples
	if r.paused {
		count = wall - r.wall
	}
	// Device callbacks supply blocks. Polling at render rate would consume future samples as silence.
	if !flush && !r.paused {
		count -= audioBlock
		if count < audioBlock {
			return
		}
		count -= count % audioBlock
	}
	r.wall = wall
	if r.input == nil {
		r.missing += total - r.samples
		r.samples = total
		return
	}
	if count > audioBuffers*audioBlock {
		// Limit work on the render thread, including a long sleep or paused interval.
		r.input.Discard(count - audioBuffers*audioBlock)
		if !r.paused {
			r.samples += count - audioBuffers*audioBlock
			r.missing += count - audioBuffers*audioBlock
		}
		count = audioBuffers * audioBlock
	}
	for count > 0 {
		n := min(count, audioBlock)
		p := r.scratch[:2*n]
		var lost int
		if input, ok := r.input.(interface{ ReadPaced([]float32, int) int }); ok && !r.paused {
			lost = input.ReadPaced(p, int(total-r.samples-n))
		} else {
			lost = r.input.Read(p)
		}
		if !r.paused {
			select {
			case b := <-r.buffers:
				Quantize(b, p)
				r.enqueue(packet{pcm: b[:2*n], first: r.samples})
				r.missing += int64(lost)
			default:
				r.missing += n
			}
			r.samples += n
		}
		count -= n
	}
}

// Quantize converts normalized mixer output to signed PCM16 for live and offline recording.
func Quantize(b []int16, p []float32) {
	for i, s := range p {
		if math.IsNaN(float64(s)) {
			s = 0
		}
		b[i] = int16(math.Round(float64(min(max(s, -1), 1)) * 32767))
	}
}

// After the queue closes, only the writer reads the tap. Bound the wait even if the device disappears.
func (r *Live) finishAudio(w *matroska.Writer) error {
	if r.tail == 0 {
		return nil
	}
	feed := r.input.(bufferedMix)
	ctx, cancel := context.WithTimeout(r.ctx, 50*time.Millisecond)
	defer cancel()
	for !feed.ReadyPCM(int(r.tail)) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(time.Millisecond):
		}
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	var b [2 * audioBlock]int16
	for left := r.tail; left > 0; {
		n := min(left, audioBlock)
		p := r.scratch[:n*2]
		r.tailMissing += int64(feed.Read(p))
		Quantize(b[:], p)
		if err := w.Audio(b[:n*2]); err != nil {
			return err
		}
		left -= n
	}
	return nil
}

func (r *Live) encode(dst io.WriteSeeker) error {
	f := r.plan.Config().Format
	w, err := matroska.NewWriter(dst, f)
	if err != nil {
		return err
	}
	var next int64
	var silence [2 * audioBlock]int16
	fill := func(to int64) error {
		for next < to {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			n := min(to-next, audioBlock)
			if err := w.Audio(silence[:n*2]); err != nil {
				return err
			}
			next += n
		}
		return nil
	}
	updateSize := func() {
		if pos, err := dst.Seek(0, io.SeekCurrent); err == nil {
			r.size.Store(pos)
		}
	}
	for {
		select {
		case <-r.ctx.Done():
			return r.ctx.Err()
		case b, ok := <-r.queue:
			if !ok {
				if r.written.Load() == 0 || r.duration() == 0 {
					return ErrEmpty
				}
				if err = fill(r.samples); err != nil {
					return err
				}
				if err = r.finishAudio(w); err != nil {
					return err
				}
				if err = w.Close(max(int64(r.duration()), r.lastPTS+1)); err != nil {
					return err
				}
				updateSize()
				return r.ctx.Err()
			}
			if b.img != nil {
				select {
				case <-r.ctx.Done():
					return r.ctx.Err()
				case err = <-b.img.ready:
					if err != nil {
						return err
					}
				}
				elapsed := int64(b.img.elapsed)
				r.lastEncode.Store(elapsed)
				r.totalEncode.Add(elapsed)
				r.maxEncode.Store(max(r.maxEncode.Load(), elapsed))
				err = w.WritePicture(b.pts, &b.img.encoded)
				r.pictures <- b.img
				if err != nil {
					return err
				}
				r.written.Add(1)
			} else {
				if err = fill(b.first); err != nil {
					return err
				}
				err = w.Audio(b.pcm)
				next += int64(len(b.pcm) / 2)
				r.buffers <- b.pcm[:cap(b.pcm)]
				if err != nil {
					return err
				}
			}
			updateSize()
		}
	}
}
