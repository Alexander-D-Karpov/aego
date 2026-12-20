package matroska

import (
	"bytes"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func testClip(t *testing.T) []byte {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "probe.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w, err := NewWriter(f, Format{Width: 16, Height: 12, Rate: 48000, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for i, ns := range []int64{0, 40_000_000, 100_000_000} {
		for p := 0; p < len(img.Pix); p += 4 {
			img.Pix[p+i] = 255
			img.Pix[p+3] = 255
		}
		if err := w.Frame(ns, img); err != nil {
			t.Fatal(err)
		}
		samples := make([]int16, 2*[]int{1920, 2880, 1920}[i])
		if i == 1 {
			samples[0] = 1234
			samples[1] = -213
		}
		if err := w.Audio(samples); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(140_000_000); err != nil {
		t.Fatal(err)
	}
	if err = w.Frame(150_000_000, img); err == nil {
		t.Fatal("write after close")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestVariablePresentation(t *testing.T) {
	data := testClip(t)
	m, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Frames() != 3 || m.Duration() != 140_000_000 || m.Samples() != 6720 || m.Format() != (Format{Width: 16, Height: 12, Rate: 48000, Channels: 2}) {
		t.Fatal(m)
	}
	for ns, want := range map[int64]int{-1: -1, 0: 0, 39_999_999: 0, 40_000_000: 1, 99_999_999: 1, 100_000_000: 2, 139_999_999: 2, 140_000_000: -1} {
		if got := m.FrameAt(ns); got != want {
			t.Fatalf("at %d got %d want %d", ns, got, want)
		}
	}
	img, err := m.Decode(0)
	if err != nil {
		t.Fatal(err)
	}
	c := color.RGBAModel.Convert(img.At(5, 5)).(color.RGBA)
	if c.R < 240 || c.G > 10 || c.B > 10 {
		t.Fatal(c)
	}
	var v [6]int16
	n, err := m.ReadPCM(v[:], 1919)
	if n != 3 || err != nil || v != [6]int16{0, 0, 1234, -213, 0, 0} {
		t.Fatal(n, err, v)
	}
	for _, offset := range []int64{m.Samples(), 1 << 62, math.MaxInt64} {
		if n, err := m.ReadPCM(v[:], offset); n != 0 || err != io.EOF {
			t.Fatalf("after end (%d): %d %v", offset, n, err)
		}
	}
	if n, err := m.ReadPCM(v[:], m.Samples()-1); n != 1 || err != io.EOF {
		t.Fatalf("short read: %d %v", n, err)
	}
}

func TestRejectMalformed(t *testing.T) {
	data := testClip(t)
	for _, n := range []int{0, 1, 4, 15, len(data) - 1} {
		if _, err := Open(bytes.NewReader(data[:n]), int64(n)); err == nil {
			t.Fatal("truncated", n)
		}
	}
	for _, bad := range [][]byte{
		bytes.Replace(data, []byte("V_MJPEG"), []byte("V_WRONG"), 1),
		bytes.Replace(data, []byte("matroska"), []byte("bad type"), 1),
		bytes.Replace(data, []byte("A_PCM/INT/LIT"), []byte("wrong encoding"), 1),
	} {
		if _, err := Open(bytes.NewReader(bad), int64(len(bad))); err == nil {
			t.Fatal("unsupported stream")
		}
	}
	bad := bytes.Replace(data, num(0xb0, 16), num(0xb0, 17), 1)
	m, err := Open(bytes.NewReader(bad), int64(len(bad)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Decode(0); err != errFormat {
		t.Fatalf("frame and track size mismatch: %v", err)
	}
	dst, err := os.Create(filepath.Join(t.TempDir(), "bad.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	for _, f := range []Format{{Width: math.MaxInt, Height: 16}, {Width: 4096, Height: math.MaxInt}, {Width: 16, Height: 16, Channels: 4, Rate: 48000}, {Width: 24, Height: 2, Rate: 16}} {
		if _, err := NewWriter(dst, f); err == nil {
			t.Fatal(f)
		}
	}
}
