package matroska

import (
	"encoding/binary"
	"io"
)

// Clip owns a non-destructive window on a movie. The end time is exclusive.
type Clip struct {
	*Movie
	In, Out int64
	Poster  int
	Loop    bool
}

const clipHeader = 24
const MaxClipBytes = clipHeader + MaxIndexBytes

func (c *Clip) Validate() error {
	if c == nil || c.Movie == nil || c.In < 0 || c.In >= c.Out || c.Out > c.Duration() || c.Poster < 0 || c.Poster >= c.Frames() {
		return errTime
	}
	return nil
}
func (c *Clip) MarshalBinary() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	b := make([]byte, clipHeader, clipHeader+headerSize+(len(c.audio)+len(c.video))*packetSize)
	binary.LittleEndian.PutUint64(b, uint64(c.In))
	binary.LittleEndian.PutUint64(b[8:], uint64(c.Out))
	binary.LittleEndian.PutUint32(b[16:], uint32(c.Poster))
	if c.Loop {
		b[20] = 1
	}
	return append(b, c.Index()...), nil
}

func OpenClip(b []byte, src io.ReaderAt, length int64) (*Clip, error) {
	if len(b) < clipHeader || binary.LittleEndian.Uint32(b[20:]) > 1 {
		return nil, errData
	}
	m, err := OpenIndex(b[clipHeader:], src, length)
	if err != nil {
		return nil, err
	}
	c := &Clip{Movie: m, In: int64(binary.LittleEndian.Uint64(b)), Out: int64(binary.LittleEndian.Uint64(b[8:])), Poster: int(binary.LittleEndian.Uint32(b[16:])), Loop: b[20] == 1}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// CheckPictures runs during import, before any frame can be submitted for playback.
func (m *Movie) CheckPictures() error {
	for i := range m.video {
		if _, err := m.picture(i); err != nil {
			return err
		}
	}
	return nil
}
