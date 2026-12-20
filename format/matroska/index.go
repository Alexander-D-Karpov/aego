package matroska

import (
	"encoding/binary"
	"io"
)

// Offset tables are independent of package paths and compression. Times are nanoseconds for images and sample frames for audio.
const indexMagic = "AEVI\x01\x00\x00\x00"
const headerSize = 56
const packetSize = 20
const MaxIndexBytes = headerSize + packetSize*maxPackets

func (m *Movie) Index() []byte {
	b := make([]byte, 0, headerSize+packetSize*(len(m.video)+len(m.audio)))
	b = append(b, indexMagic...)
	for _, v := range []int{m.fmt.Width, m.fmt.Height, m.fmt.Rate, m.fmt.Channels, len(m.video), len(m.audio)} {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	for _, v := range []int64{m.duration, m.samples, m.length} {
		b = binary.LittleEndian.AppendUint64(b, uint64(v))
	}
	for _, packets := range [][]packet{m.video, m.audio} {
		for _, p := range packets {
			b = binary.LittleEndian.AppendUint64(b, uint64(p.offset))
			b = binary.LittleEndian.AppendUint64(b, uint64(p.pts))
			b = binary.LittleEndian.AppendUint32(b, uint32(p.size))
		}
	}
	return b
}

// OpenIndex validates the complete seek table without reading any media payload.
func OpenIndex(b []byte, src io.ReaderAt, length int64) (*Movie, error) {
	if len(b) < headerSize || len(b) > MaxIndexBytes || string(b[:8]) != indexMagic || src == nil || length <= 0 || length > maxFile {
		return nil, errData
	}
	u32 := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	i64 := func(i int) int64 { return int64(binary.LittleEndian.Uint64(b[i:])) }
	f := Format{Width: u32(8), Height: u32(12), Rate: u32(16), Channels: u32(20)}
	nv, na := u32(24), u32(28)
	if !f.valid() || nv < 1 || nv > maxPictures || na < 0 || na > maxPackets-nv || headerSize+(nv+na)*packetSize != len(b) || i64(48) != length {
		return nil, errFormat
	}
	dur, samples := i64(32), i64(40)
	if dur <= 0 || dur > maxDuration || samples < 0 || samples > int64(f.Rate)*(maxDuration/Second+1) || (na == 0) != (f.Channels == 0) || (na == 0) != (samples == 0) {
		return nil, errTime
	}
	if na > 0 && abs(sampleTime(samples, f.Rate)-dur) > 1_000_000+Second/int64(f.Rate)+1 {
		return nil, errTime
	}
	m := &Movie{src: src, length: length, fmt: f, duration: dur, samples: samples, video: make([]packet, nv), audio: make([]packet, na)}
	var start int64
	for i := 0; i < nv+na; i++ {
		at := headerSize + i*packetSize
		p := packet{offset: i64(at), pts: i64(at + 8), size: u32(at + 16)}
		if p.size <= 0 || p.offset < 0 || p.offset > length-int64(p.size) {
			return nil, errData
		}
		if i < nv {
			if p.size > maxJPEG || p.pts >= dur || i == 0 && p.pts != 0 || i > 0 && m.video[i-1].pts >= p.pts {
				return nil, errData
			}
			m.video[i] = p
		} else {
			channels := f.Channels * 2
			if p.pts != start || p.size > maxPCM || p.size%channels != 0 {
				return nil, errData
			}
			start += int64(p.size / channels)
			m.audio[i-nv] = p
		}
	}
	if start != samples {
		return nil, errData
	}
	return m, nil
}
