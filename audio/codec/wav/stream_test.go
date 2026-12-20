package wav

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type short struct{ bytes.Buffer }

func (s *short) Write(p []byte) (int, error) { return s.Buffer.Write(p[:len(p)-1]) }

func TestStreamingPCM(t *testing.T) {
	var b bytes.Buffer
	if _, err := NewPCM16(&b, 48000, 2, 1<<30); !errors.Is(err, ErrLength) || b.Len() != 0 {
		t.Fatal(err, b.Len())
	}
	if _, err := NewPCM16(&short{}, 48000, 2, 1); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal(err)
	}
	s, err := NewPCM16(&b, 48000, 2, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if s.WriteFrames([]int16{1}) != ErrLength || s.Finish() != ErrLength {
		t.Fatal("bad length accepted")
	}
	if err = s.WriteFrames([]int16{-32768, 16384}); err != nil {
		t.Fatal(err)
	}
	if err = s.WriteFrames(make([]int16, 9998)); err != nil {
		t.Fatal(err)
	}
	if s.Finish() != nil || s.WriteFrames([]int16{1, 2}) != ErrLength {
		t.Fatal("size mismatch")
	}
	dec, err := Open(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	var p [2]float32
	if _, err = dec.Read(p[:]); err != nil || dec.Info().Frames != 5000 || p != [2]float32{-1, .5} {
		t.Fatal(p, dec.Info(), err)
	}
}
