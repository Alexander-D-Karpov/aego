package matroska

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"math"
	"testing"
)

func TestBoundedRecord(t *testing.T) {
	b := NewBuffer(512)
	if n, err := b.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if _, err := b.Seek(1, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Seek(math.MaxInt64, io.SeekCurrent); err == nil {
		t.Fatal("overflow")
	}
	if _, err := b.Seek(-4, io.SeekEnd); err == nil {
		t.Fatal("negative")
	}
	if _, err := b.Write(make([]byte, 512)); err != errLimit {
		t.Fatal("exceeded budget", err)
	}
	if _, err := b.Write([]byte{'d'}); err != nil || string(b.Bytes()) != "adc" || cap(b.Bytes()) > 512 {
		t.Fatal("patch", err)
	}
}

func TestVideoOnly(t *testing.T) {
	for _, limit := range []int{200, 4096} {
		b := NewBuffer(limit)
		w, err := NewWriter(b, Format{Width: 80, Height: 16})
		if err != nil {
			t.Fatal(err)
		}
		pic := image.NewGray(image.Rect(0, 0, 80, 16))
		pic.SetGray(1, 1, color.Gray{Y: 255})
		if err := w.Frame(1, pic); err != errTime {
			t.Fatal("late first frame")
		}
		err = w.Frame(0, pic)
		if limit == 200 {
			if err != errLimit || w.Close(Second) != errLimit {
				t.Fatal("overflow finalized", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = w.Frame(0, pic); err != errTime {
			t.Fatal("duplicate frame", err)
		}
		if err = w.Audio([]int16{1}); err != errFormat {
			t.Fatal("audio without track", err)
		}
		if err = w.Close(Second); err != nil {
			t.Fatal(err)
		}
		m, err := Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
		if err != nil || m.Samples() != 0 || m.FrameAt(Second-1) != 0 {
			t.Fatal("silent", err)
		}
		if _, err = m.Decode(0); err != nil {
			t.Fatal(err)
		}
	}
}
