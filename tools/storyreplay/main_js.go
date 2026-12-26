package main

import (
	"encoding/json"
	"syscall/js"
	"time"

	"go.akarpov.ru/aego/runtime/player"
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
	data := v
	if v.Get("paged").Truthy() {
		data = js.Global().Get("aegoData")
	}
	b, err := player.TakeWebBundle(data)
	if err != nil {
		return nil, err
	}
	if v.Get("paged").Truthy() {
		return pagedMovie(b, v.Get("partial").Bool())
	}
	return play(player.Config{Bundle: b}, r)
}
