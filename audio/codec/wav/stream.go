package wav

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

var ErrLength = errors.New("wav: PCM length does not match the declared frame count or exceeds the RIFF limit")

// PCM16 writes a known sample count directly to the caller's stream.
type PCM16 struct {
	dst      io.Writer
	channels int
	left     int64
	buf      [8192]byte
	err      error
}

func NewPCM16(dst io.Writer, rate, channels int, frames int64) (*PCM16, error) {
	if dst == nil || rate < 1 || rate > maxRate || (channels != 1 && channels != 2) {
		return nil, errFormat
	}
	if frames < 1 || frames > (math.MaxUint32-36)/int64(channels*2) {
		return nil, ErrLength
	}
	size := uint32(frames * int64(channels*2))
	header := Encode(nil, rate, channels, EncodeOptions{Bits: 16})
	binary.LittleEndian.PutUint32(header[4:], size+36)
	binary.LittleEndian.PutUint32(header[40:], size)
	s := &PCM16{dst: dst, channels: channels, left: frames * int64(channels)}
	if err := s.write(header); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *PCM16) write(b []byte) error {
	n, err := s.dst.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	s.err = err
	return err
}

func (s *PCM16) WriteFrames(p []int16) error {
	if s.err != nil {
		return s.err
	}
	if len(p)%s.channels != 0 || int64(len(p)) > s.left {
		return ErrLength
	}
	for len(p) > 0 {
		n := min(len(p), len(s.buf)/2)
		for i, v := range p[:n] {
			binary.LittleEndian.PutUint16(s.buf[2*i:], uint16(v))
		}
		if err := s.write(s.buf[:n*2]); err != nil {
			return err
		}
		s.left -= int64(n)
		p = p[n:]
	}
	return nil
}

func (s *PCM16) Finish() error {
	if s.err != nil {
		return s.err
	}
	if s.left != 0 {
		return ErrLength
	}
	return nil
}
