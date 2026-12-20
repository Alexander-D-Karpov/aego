package matroska

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
	"math"
	"math/bits"
)

const (
	headerID  = 0x1a45dfa3
	segmentID = 0x18538067
	infoID    = 0x1549a966
	tracksID  = 0x1654ae6b
	clusterID = 0x1f43b675
	cuesID    = 0x1c53bb6b
)

// Writer streams one cluster per packet. Only cue offsets and one encoded image stay in memory.
type Writer struct {
	dst                               io.WriteSeeker
	fmt                               Format
	base, offset, durationAt, samples int64
	last                              int64
	packets                           int
	cues                              []cue
	buf                               bytes.Buffer
	err                               error
}

type cue struct{ pts, pos int64 }

func be(v uint64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	return b[8-max(1, (bits.Len64(v)+7)/8):]
}
func size(v uint64) []byte {
	// The all-ones value at each width is reserved for unknown sizes.
	return be(v | 1<<uint(max(1, (bits.Len64(v+1)+6)/7)*7))
}
func field(id uint64, b []byte) []byte {
	out := append(be(id), size(uint64(len(b)))...)
	return append(out, b...)
}
func num(id uint64, v int) []byte                { return field(id, be(uint64(v))) }
func real64(f float64) []byte                    { return binary.BigEndian.AppendUint64(nil, math.Float64bits(f)) }
func group(id uint64, children ...[]byte) []byte { return field(id, bytes.Join(children, nil)) }

func NewWriter(dst io.WriteSeeker, f Format) (*Writer, error) {
	if !f.valid() || dst == nil {
		return nil, errFormat
	}
	w := &Writer{dst: dst, fmt: f, last: -1}
	if pos, err := dst.Seek(0, io.SeekCurrent); err != nil {
		return nil, err
	} else if pos != 0 {
		return nil, errData
	}
	w.write(group(headerID, num(0x4286, 1), num(0x42f7, 1), num(0x42f2, 4), num(0x42f3, 8), field(0x4282, []byte("matroska")), num(0x4287, 4), num(0x4285, 2)))
	w.write(be(segmentID))
	w.write(make([]byte, 8))
	w.base = w.offset
	app := []byte("Aego")
	w.write(group(infoID, num(0x2ad7b1, 1), field(0x4d80, app), field(0x5741, app), field(0x4489, real64(0))))
	w.durationAt = w.offset - 8
	video := group(0xae, num(0xd7, 1), num(0x73c5, 1), num(0x83, 1), num(0x9c, 0), field(0x86, []byte("V_MJPEG")), group(0xe0, num(0xb0, f.Width), num(0xba, f.Height), group(0x55b0, num(0x55b9, 2))))
	var audio []byte
	if f.Channels > 0 {
		audio = group(0xae, num(0xd7, 2), num(0x73c5, 2), num(0x83, 2), num(0x9c, 0), field(0x86, []byte("A_PCM/INT/LIT")), group(0xe1, field(0xb5, real64(float64(f.Rate))), num(0x9f, f.Channels), num(0x6264, 16)))
	}
	w.write(group(tracksID, video, audio))
	if w.err != nil {
		return nil, w.err
	}
	return w, nil
}

func (w *Writer) write(b []byte) {
	if w.err != nil {
		return
	}
	if w.offset > maxFile-int64(len(b)) {
		w.err = errLimit
		return
	}
	n, err := w.dst.Write(b)
	w.offset += int64(n)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	w.err = err
}

func (w *Writer) block(track byte, pts int64, data []byte) error {
	if w.err != nil {
		return w.err
	}
	if w.packets >= maxPackets {
		w.err = errLimit
		return w.err
	}
	w.packets++
	stamp := field(0xe7, be(uint64(pts)))
	header := append([]byte{0xa3}, size(uint64(4+len(data)))...)
	header = append(header, 0x80|track, 0, 0, 0x80)
	w.write(append(be(clusterID), size(uint64(len(stamp)+len(header)+len(data)))...))
	w.write(stamp)
	w.write(header)
	w.write(data)
	return w.err
}

// EncodedPicture owns a reusable compressed frame. It can be prepared off the muxing thread.
type EncodedPicture struct {
	data          bytes.Buffer
	width, height int
}

func (p *EncodedPicture) Encode(img image.Image) error {
	p.width, p.height = 0, 0
	if img == nil {
		return errFormat
	}
	b := img.Bounds()
	if !(Format{Width: b.Dx(), Height: b.Dy()}).valid() {
		return errFormat
	}
	p.data.Reset()
	if err := jpeg.Encode(&p.data, img, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	if p.data.Len() > maxJPEG {
		return errLimit
	}
	p.width, p.height = b.Dx(), b.Dy()
	return nil
}

func (w *Writer) checkPicture(ns int64) error {
	if w.err != nil {
		return w.err
	}
	if ns <= w.last || ns >= maxDuration || w.last < 0 && ns != 0 {
		return errTime
	}
	if len(w.cues) >= maxPictures {
		return errLimit
	}
	return nil
}

// Frame adds an opaque image at an absolute presentation timestamp in nanoseconds.
func (w *Writer) Frame(ns int64, img image.Image) error {
	if err := w.checkPicture(ns); err != nil {
		return err
	}
	if img == nil || img.Bounds().Dx() != w.fmt.Width || img.Bounds().Dy() != w.fmt.Height {
		return errFormat
	}
	p := EncodedPicture{data: w.buf}
	err := p.Encode(img)
	w.buf = p.data
	if err != nil {
		return err
	}
	return w.writePicture(ns, &p)
}

// WritePicture writes one complete picture. The caller may reuse it after return.
func (w *Writer) WritePicture(ns int64, p *EncodedPicture) error {
	if err := w.checkPicture(ns); err != nil {
		return err
	}
	if p == nil || p.width != w.fmt.Width || p.height != w.fmt.Height {
		return errFormat
	}
	return w.writePicture(ns, p)
}

func (w *Writer) writePicture(ns int64, p *EncodedPicture) error {
	w.last = ns
	w.cues = append(w.cues, cue{ns, w.offset - w.base})
	return w.block(1, ns, p.data.Bytes())
}

// Audio appends contiguous PCM. Timestamps follow the total number of complete frames.
func (w *Writer) Audio(pcm []int16) error {
	if w.err != nil {
		return w.err
	}
	c := w.fmt.Channels
	if c == 0 || len(pcm)%c != 0 {
		return errFormat
	}
	if int64(len(pcm)/c) > int64(w.fmt.Rate)*86400-w.samples {
		return errLimit
	}
	for len(pcm) > 0 {
		n := min(len(pcm), maxPCM/2)
		w.buf.Reset()
		w.buf.Grow(n * 2)
		dst := w.buf.AvailableBuffer()
		for _, v := range pcm[:n] {
			dst = binary.LittleEndian.AppendUint16(dst, uint16(v))
		}
		if err := w.block(2, sampleTime(w.samples, w.fmt.Rate), dst); err != nil {
			return err
		}
		w.samples += int64(n / c)
		pcm = pcm[n:]
	}
	return nil
}

// Close writes the seek index and seals the segment. The caller still owns the destination.
func (w *Writer) Close(ns int64) error {
	if w.err != nil {
		return w.err
	}
	if w.last < 0 || ns <= w.last || ns > maxDuration {
		return errTime
	}
	if w.fmt.Channels != 0 && (w.samples == 0 || abs(sampleTime(w.samples, w.fmt.Rate)-ns) > Second/int64(w.fmt.Rate)+1) {
		return errTime
	}
	w.buf.Reset()
	for _, c := range w.cues {
		w.buf.Write(group(0xbb, field(0xb3, be(uint64(c.pts))), group(0xb7, num(0xf7, 1), field(0xf1, be(uint64(c.pos))))))
	}
	w.write(field(cuesID, w.buf.Bytes()))
	end := w.offset
	w.patch(w.durationAt, real64(float64(ns)))
	w.patch(w.base-8, binary.BigEndian.AppendUint64(nil, 1<<56|uint64(end-w.base)))
	if w.err != nil {
		return w.err
	}
	_, err := w.dst.Seek(end, io.SeekStart)
	w.buf = bytes.Buffer{}
	w.cues = nil
	w.err = errClosed
	return err
}

func (w *Writer) patch(at int64, b []byte) {
	if w.err != nil {
		return
	}
	if _, err := w.dst.Seek(at, io.SeekStart); err != nil {
		w.err = err
		return
	}
	w.offset = at
	w.write(b)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
