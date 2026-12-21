package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"
	"time"

	"aego/runtime/player"
)

func yieldFrame() { time.Sleep(time.Millisecond) }

func publishMovie(data []byte) error {
	v := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(v, data)
	js.Global().Set("clockMovie", v)
	return nil
}

func run() {
	g := js.Global()
	result, err := fromPage(g.Get("storyRequest"))
	if err != nil {
		g.Set("storyError", err.Error())
		return
	}
	g.Set("storyResult", string(result))
}

func fromPage(v js.Value) ([]byte, error) {
	var r request
	if err := json.Unmarshal([]byte(v.Get("request").String()), &r); err != nil {
		return nil, err
	}
	copyBytes := func(v js.Value) []byte {
		data := make([]byte, v.Get("byteLength").Int())
		js.CopyBytesToGo(data, v)
		return data
	}
	b := &player.Bundle{Manifest: copyBytes(v.Get("manifest")), Files: map[string][]byte{}}
	files := v.Get("files")
	keys := js.Global().Get("Object").Call("keys", files)
	for i := 0; i < keys.Length(); i++ {
		k := keys.Index(i).String()
		b.Files[k] = copyBytes(files.Get(k))
	}
	if len(b.Files) == 0 {
		return nil, fmt.Errorf("missing project data")
	}
	return play(player.Config{Bundle: b}, r)
}
