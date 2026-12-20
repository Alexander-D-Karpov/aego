package main

import (
	"encoding/binary"
	"syscall/js"
)

type output struct {
	frame, data, audio js.Value
	buf                []byte
}

func (o output) present(i int, pixels []byte, pcm []int16) error {
	for j, v := range pcm {
		binary.LittleEndian.PutUint16(o.buf[j*2:], uint16(v))
	}
	js.CopyBytesToJS(o.data, pixels)
	js.CopyBytesToJS(o.audio, o.buf)
	o.frame.Invoke(i, o.data, o.audio)
	return nil
}

func array(n int) js.Value { return js.Global().Get("Uint8Array").New(n) }
func main() {
	// The test page supplies a local File buffer and consumes the frames synchronously.
	js.Global().Set("probeMovie", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) != 2 || !a[0].InstanceOf(js.Global().Get("Uint8Array")) || a[0].Length() > maxBytes || a[1].Type() != js.TypeFunction {
			return "invalid fixture"
		}
		data := make([]byte, a[0].Length())
		js.CopyBytesToGo(data, a[0])
		b, err := transcode(data, output{a[1], array(width * height * 4), array(samples * 4), make([]byte, samples*4)})
		if err != nil {
			return err.Error()
		}
		result := array(len(b))
		js.CopyBytesToJS(result, b)
		return result
	}))
	select {}
}
