// Package matroska reads and writes indexed Matroska movies with independent JPEG frames and optional PCM16 audio.
package matroska

import (
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"sort"
)

const (
	Second      = 1_000_000_000
	maxDuration = 24 * 3600 * Second
	maxPictures = 1 << 20
	maxPackets  = 1 << 22
	maxJPEG     = 32 << 20
	maxPCM      = 1 << 20
	maxFile     = 1 << 40
)

var (
	errData   = errors.New("matroska: invalid or truncated element")
	errLimit  = errors.New("matroska: movie exceeds the size or time limit")
	errFormat = errors.New("matroska: expected Motion JPEG and optional mono or stereo 16-bit little-endian PCM")
	errTime   = errors.New("matroska: invalid presentation time or duration")
	errClosed = errors.New("matroska: writer is closed")
)

type Format struct {
	Width, Height  int
	Rate, Channels int
}

func (f Format) valid() bool {
	return f.Width > 0 && f.Width <= 4096 && f.Height > 0 && f.Height <= 4096 &&
		(f.Rate == 0 && f.Channels == 0 || f.Rate >= 8000 && f.Rate <= 192000 && (f.Channels == 1 || f.Channels == 2))
}

type packet struct {
	offset, pts int64
	size        int
}

// Movie holds file offsets only. The caller owns the ReaderAt for the full lifetime of the index.
type Movie struct {
	src               io.ReaderAt
	fmt               Format
	duration, samples int64
	length            int64
	video, audio      []packet
}

func (m *Movie) Format() Format  { return m.fmt }
func (m *Movie) Duration() int64 { return m.duration }
func (m *Movie) Frames() int     { return len(m.video) }
func (m *Movie) Samples() int64  { return m.samples }
func (m *Movie) PTS(index int) int64 {
	if uint(index) >= uint(len(m.video)) {
		return -1
	}
	return m.video[index].pts
}

// FrameAt returns the index of the frame visible at ns, or -1 outside the movie.
func (m *Movie) FrameAt(ns int64) int {
	if ns < 0 || ns >= m.duration {
		return -1
	}
	return sort.Search(len(m.video), func(i int) bool { return m.video[i].pts > ns }) - 1
}

func (m *Movie) Decode(index int) (image.Image, error) {
	r, err := m.picture(index)
	if err != nil {
		return nil, err
	}
	return jpeg.Decode(r)
}

func (m *Movie) picture(index int) (*io.SectionReader, error) {
	if uint(index) >= uint(len(m.video)) {
		return nil, errTime
	}
	p := m.video[index]
	r := io.NewSectionReader(m.src, p.offset, int64(p.size))
	config, err := jpeg.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	if config.Width != m.fmt.Width || config.Height != m.fmt.Height {
		return nil, errFormat
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return r, nil
}

// ReadPCM reads whole interleaved frames starting at a per-channel sample index.
func (m *Movie) ReadPCM(dst []int16, start int64) (int, error) {
	ch := m.fmt.Channels
	if ch == 0 || start < 0 || len(dst)%ch != 0 {
		return 0, errFormat
	}
	if len(dst) == 0 {
		return 0, nil
	}
	if start >= m.samples {
		return 0, io.EOF
	}
	i := sort.Search(len(m.audio), func(i int) bool { return m.audio[i].pts > start }) - 1
	var buf [4096]byte
	n := 0
	for len(dst) > 0 && i >= 0 && i < len(m.audio) {
		p := m.audio[i]
		pos := (start - p.pts) * int64(ch*2)
		for pos < int64(p.size) && len(dst) > 0 {
			size := min(int64(len(buf)), int64(p.size)-pos, int64(len(dst))*2)
			if _, err := m.src.ReadAt(buf[:size], p.offset+pos); err != nil {
				return n, err
			}
			for j := 0; j < int(size/2); j++ {
				dst[j] = int16(binary.LittleEndian.Uint16(buf[2*j:]))
			}
			dst = dst[size/2:]
			frames := int(size) / (ch * 2)
			n += frames
			start += int64(frames)
			pos += size
		}
		i++
	}
	if len(dst) > 0 {
		return n, io.EOF
	}
	return n, nil
}

func sampleTime(samples int64, rate int) int64 {
	return samples/int64(rate)*Second + samples%int64(rate)*Second/int64(rate)
}
