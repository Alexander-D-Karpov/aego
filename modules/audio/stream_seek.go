package audio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

type streamSeekTimeline struct {
	origin             int64
	rate               int
	loopStart, loopEnd int64
	loop               bool
}

type streamSeekRequest struct {
	ctx      context.Context
	cancel   context.CancelFunc
	mixer    *mix.Mixer
	voice    mix.VoiceID
	id       ids.AssetID
	epoch    uint64
	rate     int
	paused   bool
	loop     bool
	frame    int64
	gain     float32
	artifact asset.AudioArtifact
	decoder  previewDecoder
}

type streamSeekResult struct {
	request  *streamSeekRequest
	prepared *preparedStreamSeek
	detach   func() bool
	err      error
}

type pendingStreamReplacement struct {
	old, next mix.VoiceID
	prepared  *preparedStreamSeek
}

// The owner thread allows at most one preparation, one queued replacement and two retiring feeders.
type previewStreamSeek struct {
	guard    *previewSeekGuard
	latest   *seekDestination
	current  func() bool
	request  *streamSeekRequest
	result   <-chan streamSeekResult
	pending  *pendingStreamReplacement
	draining [2]<-chan struct{}
	blocked  bool // fail closed if an invariant would exceed the cleanup bound
	err      error
}

func (q *previewStreamSeek) reap() {
	for i, done := range q.draining {
		if done == nil {
			continue
		}
		select {
		case <-done:
			q.draining[i] = nil
		default:
		}
	}
}

func (q *previewStreamSeek) track(done <-chan struct{}) {
	if done == nil {
		return
	}
	q.reap()
	select {
	case <-done:
		return
	default:
	}
	for _, old := range q.draining {
		if old == done {
			return
		}
	}
	for i, old := range q.draining {
		if old == nil {
			q.draining[i] = done
			return
		}
	}
	q.blocked = true
}

func (q *previewStreamSeek) busy() bool {
	q.reap()
	return q.latest != nil || q.blocked || q.guard != nil || q.request != nil || q.pending != nil || q.draining[0] != nil || q.draining[1] != nil
}

// SeekPreviewStream requests one private source-frame seek on the owner thread; nil means requested, buffered output remains, and pending must clear before retry.
func (m *Module) SeekPreviewStream(frame int64) error {
	if m == nil || m.mixer == nil || !m.mixer.Live(m.preview) || m.previewArtifact == nil ||
		m.previewRate > 0 || !m.previewArtifact.Stream {
		return errors.New("audio: there is no active streaming preview to seek")
	}
	q, a := &m.streamSeek, m.previewArtifact
	if q.busy() {
		return errors.New("audio: the previous stream seek is still finishing")
	}
	// Starting advances the epoch; the saturated value cannot distinguish later actions.
	if m.PreviewEpoch() >= ^uint64(0)-1 {
		return errors.New("audio: preview generation is exhausted")
	}
	if !m.previewGuard || a.Frames <= 0 || a.Frames > 1<<53 || frame < 0 || frame >= a.Frames || len(a.Data) > MaxPrivatePreviewPayloadBytes {
		return errors.New("audio: stream seek frame or source size is invalid")
	}
	if m.previewLoop && a.LoopStart >= 0 && a.LoopEnd > a.LoopStart && a.LoopEnd <= a.Frames && frame >= a.LoopEnd {
		return errors.New("audio: stream seek is beyond the loop end")
	}
	copyArtifact := *a
	copyArtifact.Data = bytes.Clone(a.Data)
	if sha256.Sum256(copyArtifact.Data) != m.previewDigest {
		return errors.New("audio: the preview source changed before seeking")
	}
	m.startStreamSeek(frame, copyArtifact)
	return nil
}

// startStreamSeek owns a checked snapshot; the caller validates its generation and excludes concurrent seeks.
func (m *Module) startStreamSeek(frame int64, copyArtifact asset.AudioArtifact) {
	q := &m.streamSeek
	ctx, cancel := context.WithCancel(context.Background())
	m.bumpPreviewEpoch()
	r := &streamSeekRequest{ctx: ctx, cancel: cancel, mixer: m.mixer, voice: m.preview, id: m.previewID,
		epoch: m.PreviewEpoch(), rate: m.mixer.SampleRate(), paused: m.previewPaused,
		loop: m.previewLoop, frame: frame, gain: m.previewGain, artifact: copyArtifact, decoder: m.previewDecoder}
	out := make(chan streamSeekResult, 1)
	q.request, q.result, q.err = r, out, nil
	go func() {
		result := streamSeekResult{request: r}
		defer func() {
			if value := recover(); value != nil {
				result.err = fmt.Errorf("audio: stream seek worker panicked: %v", value)
			}
			if result.prepared != nil {
				// Stop a cancelled feeder even if shutdown prevents another owner-thread poll.
				result.detach = context.AfterFunc(r.ctx, result.prepared.cancel)
			}
			r.artifact.Data = nil
			out <- result
		}()
		if r.decoder != nil {
			d, err := r.decoder.open(r.artifact.Data)
			if err != nil {
				result.err = err
				return
			}
			result.prepared, result.err = prepareStreamSeekDecoder(r.ctx, &r.artifact, r.frame, r.loop, r.rate, d)
		} else {
			result.prepared, result.err = prepareStreamSeek(r.ctx, &r.artifact, r.frame, r.loop, r.rate)
		}
	}()
}

// PreviewStreamSeekPending covers memory/stream guards, preparation, acknowledgement and cleanup, not output drain.
func (m *Module) PreviewStreamSeekPending() bool {
	return m != nil && m.streamSeek.busy()
}

// TakePreviewStreamSeekError returns and clears the background error; cancellation by another accepted preview action is not an error.
func (m *Module) TakePreviewStreamSeekError() error {
	if m == nil {
		return nil
	}
	err := m.streamSeek.err
	m.streamSeek.err = nil
	return err
}

func (m *Module) cancelStreamSeekPreparation() {
	m.streamSeek.guard = nil
	m.streamSeek.latest = nil
	m.streamSeek.current = nil
	if r := m.streamSeek.request; r != nil {
		r.cancel()
	}
}

func (m *Module) discardStreamSeek(result streamSeekResult) {
	if result.detach != nil {
		result.detach()
	}
	result.request.cancel()
	if result.prepared != nil {
		result.prepared.cancel()
		m.streamSeek.track(result.prepared.done)
	}
}

func (m *Module) pollStreamSeek() {
	q := &m.streamSeek
	q.reap()
	if q.current != nil && !q.current() {
		m.cancelStreamSeekPreparation()
	}
	defer func() {
		if q.guard == nil && q.request == nil && q.latest == nil {
			q.current = nil
		}
	}()
	m.reconcileStreamSeek()
	m.dispatchLatestSeek()
	m.pollPreviewSeekGuard()
	if q.result == nil {
		return
	}
	select {
	case result := <-q.result:
		q.request, q.result = nil, nil
		r, p := result.request, result.prepared
		current := r.ctx.Err() == nil && m.mixer == r.mixer && m.mixer != nil && m.preview == r.voice &&
			m.previewID == r.id && m.previewPaused == r.paused && m.PreviewEpoch() == r.epoch &&
			m.mixer.SampleRate() == r.rate && m.mixer.Live(r.voice)
		if !current || result.err != nil || p == nil {
			m.discardStreamSeek(result)
			if current && result.err != nil && !errors.Is(result.err, context.Canceled) {
				q.err = result.err
			} else if current && result.err == nil && p == nil {
				q.err = errors.New("audio: stream seek preparation returned no result")
			}
			return
		}
		select {
		case <-p.done:
			if p.err != nil {
				m.discardStreamSeek(result)
				q.err = p.err
				return
			}
		default:
		}
		// Detach cancellation before transfer; an already-started callback makes the result stale.
		if result.detach == nil || !result.detach() {
			m.discardStreamSeek(result)
			return
		}
		r.cancel()
		params := mix.PlayParams{Stream: p.stream, Bus: int(BusUI), Gain: r.gain,
			Pitch: 1, Loop: r.loop, Priority: musicPriority}
		next := m.mixer.ReplaceStream(r.voice, params, p.initial, r.paused)
		if !next.Valid() {
			p.cancel()
			q.track(p.done)
			q.err = errors.New("audio: could not queue stream seek playback")
			return
		}
		q.pending = &pendingStreamReplacement{old: r.voice, next: next, prepared: p}
	default:
	}
}

func (m *Module) reconcileStreamSeek() {
	q := &m.streamSeek
	p := q.pending
	if p == nil || m.mixer == nil {
		return
	}
	if m.mixer.Started(p.next) && !m.mixer.Live(p.old) {
		m.closePreviewFeeder()
		m.preview = p.next
		m.previewCancel, m.previewClose, m.previewDone = p.prepared.stop, p.prepared.cancel, p.prepared.done
		m.previewTime = &streamSeekTimeline{origin: p.prepared.origin, rate: p.prepared.stream.Rate,
			loop: p.prepared.loop, loopStart: p.prepared.loopStart, loopEnd: p.prepared.loopEnd}
		q.pending = nil
		return
	}
	if !m.mixer.Live(p.next) {
		p.prepared.cancel()
		q.track(p.prepared.done)
		q.pending = nil
		q.err = errors.New("audio: the mixer could not apply the stream seek")
		if !m.mixer.Live(p.old) {
			m.endPreview()
		}
	}
}
