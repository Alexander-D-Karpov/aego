// Command long generates ten minutes of uniquely numbered frames for archive seeking.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"

	"go.akarpov.ru/aego/format/matroska"
)

func generate(out *os.File) error {
	w, err := matroska.NewWriter(out, matroska.Format{Width: 160, Height: 90, Channels: 1, Rate: 8000})
	if err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	pcm := make([]int16, 2000)
	dark := image.NewUniform(color.RGBA{16, 34, 52, 255})
	gold := image.NewUniform(color.RGBA{238, 184, 87, 255})
	for i := range 2400 {
		draw.Draw(img, img.Rect, dark, image.Point{}, draw.Src)
		for bit := range 12 {
			if i&(1<<bit) != 0 {
				x := 8 + 12*bit
				draw.Draw(img, image.Rect(x, 12, x+9, 78), gold, image.Point{}, draw.Src)
			}
		}
		if err := w.Frame(int64(i)*matroska.Second/4, img); err != nil {
			return err
		}
		pcm[0] = int16(2000 + i)
		if err := w.Audio(pcm); err != nil {
			return err
		}
	}
	return w.Close(600 * matroska.Second)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: long new.mkv")
		os.Exit(2)
	}
	f, err := os.OpenFile(os.Args[1], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		err = generate(f)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(f.Name())
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
