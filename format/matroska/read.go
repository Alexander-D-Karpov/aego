package matroska

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/bits"
	"sort"
)

type element struct {
	id      uint64
	at, end int64
}

type parser struct {
	*Movie
	err        error
	budget     int
	unit       int64
	length     float64
	pic, sound byte
}

// VINT returns the value and its width. IDs retain the marker and sizes strip it.
func vint(b []byte, id bool) (uint64, int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n := 1 + bits.LeadingZeros8(b[0])
	if n > len(b) || id && n > 4 {
		return 0, 0
	}
	value := uint64(b[0])
	if !id {
		value -= 1 << uint(8-n)
	}
	for _, v := range b[1:n] {
		value = value<<8 | uint64(v)
	}
	if !id && value == (1<<uint(n*7))-1 {
		return 0, 0
	}
	return value, n
}

func (p *parser) read(b []byte, at int64) {
	if p.err != nil {
		return
	}
	n, err := p.src.ReadAt(b, at)
	if n != len(b) {
		p.err = io.ErrUnexpectedEOF
	} else if err != io.EOF {
		p.err = err
	}
}
func (p *parser) children(e element, visit func(element)) {
	var b [12]byte
	for offset := e.at; p.err == nil && offset < e.end; {
		if p.budget <= 0 {
			p.err = errLimit
			return
		}
		p.budget--
		header := b[:min(e.end-offset, 12)]
		p.read(header, offset)
		if p.err != nil {
			return
		}
		id, n := vint(header, true)
		length, m := vint(header[n:], false)
		start := offset + int64(m+n)
		if n == 0 || m == 0 || length > uint64(e.end-start) {
			p.err = errData
			return
		}
		offset = start + int64(length)
		visit(element{id, start, offset})
	}
}

func (p *parser) number(e element) uint64 {
	var b [8]byte
	n := e.end - e.at
	if n > 8 || n == 0 {
		p.err = errData
		return 0
	}
	p.read(b[8-n:], e.at)
	return binary.BigEndian.Uint64(b[:])
}
func (p *parser) real(e element) float64 {
	v := p.number(e)
	switch e.end - e.at {
	case 4:
		return float64(math.Float32frombits(uint32(v)))
	case 8:
		return math.Float64frombits(v)
	}
	p.err = errData
	return 0
}
func (p *parser) name(e element) string {
	if e.end-e.at > 64 {
		p.err = errFormat
		return ""
	}
	b := make([]byte, e.end-e.at)
	p.read(b, e.at)
	return string(b)
}

func (p *parser) track(e element) {
	var id, kind, width, height, channels, depth uint64
	var rate float64
	var codec string
	channels = 1
	p.children(e, func(field element) {
		switch field.id {
		case 0xd7:
			id = p.number(field)
		case 0x83:
			kind = p.number(field)
		case 0x86:
			codec = p.name(field)
		case 0x6d80, 0x23314f, 0x56aa:
			p.err = errFormat
		case 0xe0:
			p.children(field, func(v element) {
				switch v.id {
				case 0xb0:
					width = p.number(v)
				case 0xba:
					height = p.number(v)
				}
			})
		case 0xe1:
			p.children(field, func(v element) {
				switch v.id {
				case 0xb5:
					rate = p.real(v)
				case 0x9f:
					channels = p.number(v)
				case 0x6264:
					depth = p.number(v)
				}
			})
		}
	})
	if p.err != nil {
		return
	}
	if id < 1 || id > 126 || byte(id) == p.pic || byte(id) == p.sound {
		p.err = errFormat
		return
	}
	switch {
	case kind == 1 && codec != "V_MJPEG", kind == 2 && codec != "A_PCM/INT/LIT":
		p.err = fmt.Errorf("%w, track %d uses %q", errFormat, id, codec)
	case kind == 1 && p.pic == 0 && codec == "V_MJPEG" && width >= 1 && width <= 4096 && height >= 1 && height <= 4096:
		p.fmt.Width, p.fmt.Height = int(width), int(height)
		p.pic = byte(id)
	case kind == 2 && p.sound == 0 && codec == "A_PCM/INT/LIT" && depth == 16 && channels >= 1 && channels <= 2 && rate >= 8000 && rate <= 192000 && math.Trunc(rate) == rate:
		p.fmt.Rate, p.fmt.Channels = int(rate), int(channels)
		p.sound = byte(id)
	default:
		p.err = errFormat
	}
}

func (p *parser) cluster(e element) {
	stamp := int64(-1)
	p.children(e, func(v element) {
		switch v.id {
		case 0xe7:
			n := p.number(v)
			if stamp >= 0 || n > maxDuration/uint64(p.unit) {
				p.err = errTime
				return
			}
			stamp = int64(n)
		case 0xa0:
			p.err = errFormat // BlockGroup is outside the independent-frame profile.
		case 0xa3:
			if stamp < 0 || v.end-v.at <= 4 || v.end-v.at > maxJPEG+4 || len(p.video)+len(p.audio) >= maxPackets {
				p.err = errLimit
				return
			}
			var b [4]byte
			p.read(b[:], v.at)
			if p.err != nil {
				return
			}
			if b[0]&0x80 == 0 || b[3]&0x0e != 0 {
				p.err = errFormat
				return
			}
			t := stamp + int64(int16(binary.BigEndian.Uint16(b[1:])))
			if t < 0 || t > (maxDuration-1)/p.unit {
				p.err = errTime
				return
			}
			block := packet{v.at + 4, t * p.unit, int(v.end - v.at - 4)}
			switch id := b[0] & 0x7f; {
			case id != 0 && id == p.pic:
				if len(p.video) >= maxPictures {
					p.err = errLimit
					return
				}
				if b[3]&0x80 == 0 {
					p.err = errFormat
					return
				}
				p.video = append(p.video, block)
			case id != 0 && id == p.sound:
				if block.size > maxPCM || block.size%(2*p.fmt.Channels) != 0 {
					p.err = errFormat
					return
				}
				p.audio = append(p.audio, block)
			default:
				p.err = errFormat
			}
		}
	})
}
func (p *parser) segment(e element) {
	var info, tracks bool
	p.children(e, func(v element) {
		switch v.id {
		case infoID:
			if info {
				p.err = errData
				return
			}
			info = true
			p.children(v, func(f element) {
				switch f.id {
				case 0x2ad7b1:
					p.unit = int64(p.number(f))
				case 0x4489:
					p.length = p.real(f)
				}
			})
			ns := p.length * float64(p.unit)
			if p.unit < 1 || p.unit > 1_000_000 || math.IsNaN(ns) || ns < 1 || ns > maxDuration {
				p.err = errTime
				return
			}
			p.duration = int64(math.Round(ns))
		case tracksID:
			if tracks {
				p.err = errData
				return
			}
			tracks = true
			p.children(v, func(f element) {
				if f.id == 0xae {
					p.track(f)
				}
			})
		case clusterID:
			if !info || !tracks || p.pic == 0 {
				p.err = errData
				return
			}
			p.cluster(v)
		}
	})
}

// Open indexes a finite Matroska segment. JPEG data is read only when its frame is requested.
func Open(src io.ReaderAt, length int64) (*Movie, error) {
	if src == nil || length <= 0 || length > maxFile {
		return nil, errLimit
	}
	m := &Movie{src: src, length: length}
	p := parser{Movie: m, unit: 1_000_000, budget: 16 << 20}
	header, segment := false, false
	p.children(element{end: length}, func(f element) {
		switch f.id {
		case headerID:
			if header || segment {
				p.err = errData
				return
			}
			p.children(f, func(v element) {
				switch v.id {
				case 0x4282:
					header = p.name(v) == "matroska"
				case 0x4285:
					if p.number(v) > 4 {
						p.err = errFormat
					}
				}
			})
			if !header {
				p.err = errFormat
			}
		case segmentID:
			if !header || segment {
				p.err = errData
				return
			}
			segment = true
			p.segment(f)
		default:
			p.err = errData
		}
	})
	if p.err != nil {
		return nil, p.err
	}
	if !segment || len(m.video) == 0 || !m.fmt.valid() || p.sound != 0 && len(m.audio) == 0 {
		return nil, errFormat
	}
	sort.Slice(m.video, func(i, j int) bool { return m.video[i].pts < m.video[j].pts })
	if m.video[0].pts != 0 || m.video[len(m.video)-1].pts >= m.duration {
		return nil, errTime
	}
	for i := 1; i < len(m.video); i++ {
		if m.video[i-1].pts == m.video[i].pts {
			return nil, errTime
		}
	}
	if p.sound != 0 {
		sort.SliceStable(m.audio, func(i, j int) bool { return m.audio[i].pts < m.audio[j].pts })
		for i := range m.audio {
			a := &m.audio[i]
			if abs(sampleTime(m.samples, m.fmt.Rate)-a.pts) > p.unit {
				return nil, errTime
			}
			a.pts = m.samples
			m.samples += int64(a.size / (2 * m.fmt.Channels))
		}
		if abs(sampleTime(m.samples, m.fmt.Rate)-m.duration) > p.unit+Second/int64(m.fmt.Rate)+1 {
			return nil, errTime
		}
	}
	return m, nil
}
