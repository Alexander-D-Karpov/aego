package matroska

import (
	"context"
	"errors"
	"io"
	"sync"
)

// Each page maps to an independently verified archive entry.
const PageBytes = 512 << 10
const MaxSourceBytes = 256 << 20

type ReadPage func(context.Context, int) ([]byte, error)

type page struct {
	number int
	data   []byte
}

type Pages struct {
	length int64
	fetch  ReadPage
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	cache  [4]page
}

func NewPages(parent context.Context, length int64, fetch ReadPage) (*Pages, error) {
	if parent == nil || fetch == nil || length < 1 || length > MaxSourceBytes {
		return nil, errLimit
	}
	ctx, cancel := context.WithCancel(parent)
	return &Pages{ctx: ctx, cancel: cancel, length: length, fetch: fetch}, nil
}

func (p *Pages) Close() error {
	p.cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cache = [4]page{}
	p.fetch = nil
	return nil
}

func (p *Pages) get(number int) ([]byte, error) {
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	for i, slot := range p.cache {
		if slot.number == number && slot.data != nil {
			copy(p.cache[1:i+1], p.cache[:i])
			p.cache[0] = slot
			return slot.data, nil
		}
	}
	b, err := p.fetch(p.ctx, number)
	if err != nil {
		return nil, err
	}
	if err := p.ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(b)) != min(int64(PageBytes), p.length-int64(number)*PageBytes) {
		return nil, io.ErrUnexpectedEOF
	}
	copy(p.cache[1:], p.cache[:len(p.cache)-1])
	p.cache[0] = page{number, b}
	return b, nil
}

func (p *Pages) ReadAt(b []byte, offset int64) (int, error) {
	if offset < 0 {
		return 0, errors.New("matroska: negative offset")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for n < len(b) {
		if offset >= p.length {
			return n, io.EOF
		}
		data, err := p.get(int(offset / PageBytes))
		if err != nil {
			return n, err
		}
		used := copy(b[n:], data[offset%PageBytes:])
		offset += int64(used)
		n += used
	}
	return n, nil
}
