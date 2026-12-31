package audio

import (
	"errors"

	"go.akarpov.ru/aego/asset"
)

// A newer ruler gesture can replace pending work, but cannot recall a mixer command already submitted.
type seekDestination struct {
	source   *Clip
	artifact *asset.AudioArtifact
	preview  *asset.AudioArtifact
	frame    int64
}

// RequestRulerSeek checks the owner's document revision before accepting and publishing asynchronous work.
func (m *Module) RequestRulerSeek(c *Clip, frame int64, stream bool, current func() bool) error {
	if m == nil || current != nil && !current() {
		return ErrPreviewSeekSourceChanged
	}
	var err error
	if stream {
		err = m.RequestLatestPreviewStreamSeek(c, frame)
	} else {
		err = m.RequestPreviewMemorySeek(c, frame)
	}
	if err == nil && m.streamSeek.busy() {
		m.streamSeek.current = current
	}
	return err
}

// RequestPreparedSeek uses the same immutable render that started a private audition.
func (m *Module) RequestPreparedSeek(prepared *PreparedPreview, session uint64, frame int64, current func() bool) error {
	if m == nil || prepared == nil || prepared.clip == nil || session == 0 || session == ^uint64(0) || session != m.previewSession {
		return ErrPreviewSeekSourceChanged
	}
	return m.RequestRulerSeek(prepared.clip, frame, prepared.clip.Mem == nil, current)
}

func (m *Module) RequestLatestPreviewStreamSeek(c *Clip, frame int64) error {
	if m == nil || m.mixer == nil || c == nil || c.Art == nil || m.previewArtifact == nil || m.previewID != c.ID || !m.previewGuard || !m.previewArtifact.Stream {
		return ErrPreviewSeekSourceChanged
	}
	a := m.previewArtifact
	if frame < 0 || frame >= a.Frames || m.previewLoop && a.LoopEnd > a.LoopStart && frame >= a.LoopEnd {
		return errors.New("audio: requested frame outside the current stream")
	}
	q := &m.streamSeek
	if q.blocked || m.PreviewEpoch() >= ^uint64(0)-2 {
		return errors.New("audio: preview seek is unavailable")
	}
	if !q.busy() {
		return m.RequestPreviewStreamSeek(c, frame)
	}
	if c.Art.Format != a.Format || c.Art.Rate != a.Rate || c.Art.Channels != a.Channels || c.Art.Frames != a.Frames || len(c.Art.Data) != len(a.Data) {
		return ErrPreviewSeekSourceChanged
	}
	if g := q.guard; g != nil && g.stream && g.source == c && g.sourceArtifact == c.Art && g.preview == a {
		g.frame = frame
		return nil
	}
	m.cancelStreamSeekPreparation()
	q.latest = &seekDestination{source: c, artifact: c.Art, preview: a, frame: frame}
	return nil
}

func (m *Module) dispatchLatestSeek() {
	q := &m.streamSeek
	next := q.latest
	if next == nil {
		return
	}
	q.latest = nil
	if q.blocked || next.preview != m.previewArtifact || next.source.Art != next.artifact {
		q.err = ErrPreviewSeekSourceChanged
		return
	}
	if q.busy() {
		q.latest = next
		return
	}
	if err := m.RequestPreviewStreamSeek(next.source, next.frame); err != nil {
		q.err = err
	}
}

// PreviewSeekTarget reports the requested source frame and whether a replacement has reached the mixer queue.
func (m *Module) PreviewSeekTarget() (frame int64, decoded, ok bool) {
	if m == nil {
		return
	}
	q := &m.streamSeek
	if q.latest != nil {
		return q.latest.frame, false, true
	}
	if q.guard != nil && q.guard.stream {
		return q.guard.frame, false, true
	}
	if q.request != nil && q.request.ctx.Err() == nil {
		return q.request.frame, false, true
	}
	if q.pending != nil {
		return q.pending.prepared.frame, true, true
	}
	return
}
