// Command archive renders the station camera recording for Last Signal in both languages.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
)

const (
	root   = "examples/last-signal/assets"
	fps    = 24
	rate   = 48000
	frames = 3 * fps
)

func rgb(hex int) color.RGBA { return color.RGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255} }

func frame(n int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, 320, 180))
	box := func(x, y, w, h, c int) {
		draw.Draw(dst, image.Rect(x, y, x+w, y+h), image.NewUniform(rgb(c)), image.Point{}, draw.Src)
	}
	disc := func(x, y, r, c int) {
		for dy := -r; dy <= r; dy++ {
			half := int(math.Sqrt(float64(r*r - dy*dy)))
			box(x-half, y+dy, 2*half+1, 1, c)
		}
	}
	// A growing corona reaches the relay. Its two amber banks go out in sequence.
	pulse := math.Exp(-math.Pow((float64(n)-31)/9, 2))
	for y := range 145 {
		for x := range 320 {
			d := math.Hypot(float64(x-224), float64(y-54))
			a := math.Atan2(float64(y-54), float64(x-224))
			edge := math.Sin(a*13+float64(n)*.2)*.12 + math.Sin(a*25-float64(n)*.1)*.07 + 1
			glow := math.Exp(-d/(31+pulse*49)) * edge
			v := float64(y) / 145
			dst.SetRGBA(x, y, color.RGBA{
				uint8(min(255., 6+v*19+(125+110*pulse)*glow)),
				uint8(min(255., 20+v*71+(72+116*pulse)*glow)),
				uint8(min(255., 35+v*80+(16+80*pulse)*glow)), 255})
		}
	}
	for i := range 84 {
		box((i*i*7+i*79+7)%320, (i*83+19)%108, 1, 1, 0x82bbba)
	}
	disc(224, 54, 19+int(7*pulse), 0xe88a51)
	disc(224, 54, 16+int(6*pulse), 0xffdb87)
	disc(224, 54, 13+int(5*pulse), 0xfff5d9)
	for x := range 320 {
		t := float64(x)
		y := int(106 + 14*math.Sin(t*.046) + 5*math.Cos(t*.17) + 3*math.Sin(t*.23))
		box(x, y, 1, 86, 0x225363)
		y = int(125 + 8*math.Sin(t*.09) + 4*math.Cos(t*.16))
		box(x, y, 1, 80, 0x143844)
	}
	box(0, 142, 320, 38, 0x081924)
	for i := range 14 {
		x := i*26 - 8
		h := 7 + (i*79)%19
		box(x, 143-h, 24, h, 0x0c232f)
		box(x, 143-h, 24, 2, 0x458291)
		for j := range 4 {
			if n < 32+i {
				box(x+j*5+2, 147-h, 3, 2, 0xffbd73)
			}
		}
	}
	for i := range 2 {
		x := 95 + 65*i
		y := 37 + 29*i
		for j := range 92 {
			w := 2 + j/10
			box(x-w, y+j, 2*w+1, 1, 0x091b26)
			box(x+w, y+j, 1, 1, 0x5a949f)
			if j%15 == 0 {
				box(x-w-3, y+j, w*2+7, 3, 0x183e4a)
			}
		}
		box(x-16, y+24, 32, 9, 0x081924)
		box(x-22, y+33, 44, 3, 0x092331)
		box(x-19, y+36, 38, 2, 0x487281)
		box(x-2, y-13, 4, 30, 0x071a27)
		for k := -19; k <= 19; k++ {
			dx := k - 6
			dy := k/2 - k*k/44
			box(x+dx, y+dy, 1, 4, 0x508596)
			box(x+dx, y+dy+3, 1, 4, 0x0a1b29)
		}
		if n < 33+i*8 {
			box(x-13, y+27, 26, 2, 0xffbe69)
			disc(x, y-14, 2, 0xff6f52)
		}
	}
	for x := range 320 {
		y := 74 + int(12*math.Sin((float64(x)-95)*math.Pi/65)) + max(0, x-95)*29/65
		if x < 95 {
			y = 74 + int(14*math.Sin((95-float64(x))*.03))
		}
		box(x, y, 1, 2, 0x081924)
	}
	for i := range 18 {
		x := i*20 - 8
		box(x, 148, 4, 18, 0x254453)
		box(x, 148, 3, 2, 0x6d99a2)
	}
	box(0, 151, 320, 3, 0x254453)
	box(0, 166, 320, 14, 0x07141d)
	for _, x := range []int{10, 297} {
		for _, y := range []int{10, 169} {
			box(x, y, 13, 1, 0xc5ece6)
			box(x+(x/290)*12, y-(y/160)*11, 1, 12, 0xc5ece6)
		}
	}
	disc(26, 22, 3, 0xf5705b)
	for i := range 12 {
		if n >= 33 && i > 2 {
			continue
		}
		box(36+i*4, 23-(i%4), 2, 2+i%4, 0x86f3cb)
	}
	box(32, 169, 256*n/(frames-1), 1, 0x67d7d5)
	return dst
}

func record(language string) error {
	input := filepath.Join(root, "voice", "incident."+language+".radio.wav")
	f, err := os.Open(input)
	if err != nil {
		return err
	}
	defer f.Close()
	dec, err := wav.Open(f)
	if err != nil {
		return err
	}
	defer dec.Close()
	m, err := codec.DecodeAll(dec, rate)
	if err != nil {
		return err
	}
	if m.Channels != 1 {
		return fmt.Errorf("%s must be mono", input)
	}
	pcm := make([]int16, rate*3)
	for i, v := range m.PCM {
		if i >= len(pcm) {
			if math.Abs(float64(v)) > .01 {
				return fmt.Errorf("%s: speech exceeds the cut", input)
			}
			continue
		}
		pcm[i] = int16(math.Round(float64(v) * 32767))
	}
	dst := matroska.NewBuffer(4 << 20)
	w, err := matroska.NewWriter(dst, matroska.Format{Width: 320, Height: 180, Rate: rate, Channels: 1})
	if err != nil {
		return err
	}
	for i := range frames {
		if err := w.Frame(int64(i)*matroska.Second/fps, frame(i)); err != nil {
			return err
		}
		if err := w.Audio(pcm[i*rate/fps : (i+1)*rate/fps]); err != nil {
			return err
		}
	}
	if err := w.Close(3 * matroska.Second); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "archive."+language+".mkv"), dst.Bytes(), 0644)
}

func main() {
	for _, lang := range []string{"en", "ru"} {
		if err := record(lang); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
