package matroska

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

func TestPagesAcrossBoundaries(t *testing.T) {
	raw := make([]byte, PageBytes*6+83)
	for i := range raw {
		raw[i] = byte(i*17 + i/PageBytes)
	}
	var requests []int
	p, err := NewPages(t.Context(), int64(len(raw)), func(_ context.Context, n int) ([]byte, error) {
		requests = append(requests, n)
		return raw[n*PageBytes : min((n+1)*PageBytes, len(raw))], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var buf [11]byte
	for _, at := range []int{PageBytes - 1, PageBytes*2 - 4, 72, PageBytes * 2, PageBytes*3 - 2, PageBytes*3 + 1, 0} {
		n, err := p.ReadAt(buf[:], int64(at))
		if err != nil || n != len(buf) || !bytes.Equal(raw[at:at+n], buf[:]) {
			t.Fatal(at, n, err)
		}
	}
	if len(requests) != 4 {
		t.Fatal("cache", requests)
	}
	if n, err := p.ReadAt(buf[:], int64(len(raw)-7)); n != 7 || err != io.EOF {
		t.Fatal("partial EOF", n, err)
	}
	if _, err := p.ReadAt(buf[:], PageBytes); err != nil || len(requests) != 6 {
		t.Fatal("LRU", requests, err)
	}
	if _, err := p.ReadAt(buf[:], -1); err == nil {
		t.Fatal("negative offset")
	}
}
func TestCancelPageInFlight(t *testing.T) {
	started := make(chan struct{})
	p, err := NewPages(t.Context(), 1024, func(ctx context.Context, _ int) ([]byte, error) {
		close(started)
		select {
		case <-ctx.Done():
			return make([]byte, 1024), nil
		case <-time.After(3 * time.Second):
			return nil, io.EOF
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := p.ReadAt(make([]byte, 12), 0); done <- err }()
	<-started
	p.Close()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := p.ReadAt(make([]byte, 12), 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p.Close()
}
