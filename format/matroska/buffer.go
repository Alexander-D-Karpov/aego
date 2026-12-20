package matroska

import "io"

// Buffer is a bounded destination for short in-memory recordings.
type Buffer struct {
	limit int
	data  []byte
	at    int
}

func NewBuffer(limit int) *Buffer { return &Buffer{limit: limit} }

// Bytes aliases the recorded data until the next write.
func (b *Buffer) Bytes() []byte { return b.data }

func (b *Buffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.at {
		return 0, errLimit
	}
	end := b.at + len(p)
	if end > cap(b.data) {
		data := make([]byte, end, min(b.limit, max(4096, end, cap(b.data)+cap(b.data)/2)))
		copy(data, b.data)
		b.data = data
	}
	if end > len(b.data) {
		b.data = b.data[:end]
	}
	copy(b.data[b.at:end], p)
	b.at = end
	return len(p), nil
}

func (b *Buffer) Seek(offset int64, whence int) (int64, error) {
	base := 0
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = b.at
	case io.SeekEnd:
		base = len(b.data)
	default:
		return int64(b.at), errData
	}
	if offset < -int64(base) || offset > int64(len(b.data)-base) {
		return int64(b.at), errData
	}
	b.at = base + int(offset)
	return int64(b.at), nil
}
