package art

import (
	"fmt"
	"image"
)

// Snapshot pins metadata and pixels to one revision for export, recovery and preview.
type Snapshot struct {
	owner *Document
	view  *Document
}

func (d *Document) Snapshot() (*Snapshot, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrClosed
	}
	return &Snapshot{owner: d, view: &Document{
		id: d.id, current: d.current, revision: d.revision,
		next: d.next, limits: d.limits,
	}}, nil
}

func (s *Snapshot) Info() Info              { return s.view.Info() }
func (s *Snapshot) Revision() uint64        { return s.view.revision }
func (s *Snapshot) Encode() ([]byte, error) { return s.view.Encode() }
func (s *Snapshot) Render(frame ID, opts RenderOptions) (*image.NRGBA, error) {
	return s.view.Render(frame, opts)
}

// Publish runs a non-reentrant atomic swap under the document lock only if the prepared revision is current.
func (d *Document) Publish(s *Snapshot, commit func() error) error {
	if s == nil || s.owner != d || commit == nil {
		return fmt.Errorf("art: invalid snapshot publication")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrClosed
	}
	if d.revision != s.view.revision || d.current != s.view.current {
		return ErrConflict
	}
	return commit()
}

// MarkSnapshotSaved records exactly the persisted state, not whichever newer state is active when an asynchronous writer finishes.
func (s *Session) MarkSnapshotSaved(snapshot *Snapshot) error {
	if snapshot == nil || snapshot.owner != s.Document {
		return fmt.Errorf("art: saved snapshot belongs to another document")
	}
	s.saved = Checkpoint{owner: s.Document.id, state: snapshot.view.current}
	return nil
}

// PlaybackFrames returns stable frame identities in a tag's playback order.
func (s *Snapshot) PlaybackFrames(tag ID) ([]Frame, error) {
	return frameOrder(s.view.current, tag)
}

// ExportSheet keeps pixels, rectangles, tags and durations on one revision.
func (s *Snapshot) ExportSheet(columns int, channel Channel) (Sheet, error) {
	return s.view.ExportSheet(columns, channel)
}
