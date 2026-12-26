//go:build js && aego_editor && !aego_story_try

package main

import (
	"encoding/json"
	"syscall/js"

	"go.akarpov.ru/aego/app/docsview"
	"go.akarpov.ru/aego/editor/core/play"
)

func main() {
	g := js.Global()
	api := g.Get("Object").New()
	app, err := docsview.New(docsview.Options{})
	if err != nil {
		api.Set("error", err.Error())
	} else {
		app.Session().Controller().Subscribe(func(state play.State) {
			if f := g.Get("aegoDocsPlaybackChanged"); f.Type() == js.TypeFunction {
				f.Invoke(state == play.Playing, state == play.Paused)
			}
		})
		app.OnChange = func(text string) {
			if f := g.Get("aegoDocsChanged"); f.Type() == js.TypeFunction {
				values, _ := json.Marshal(docsview.Values([]byte(text)))
				f.Invoke(text, string(values))
			}
		}
		api.Set("call", js.FuncOf(func(_ js.Value, args []js.Value) any {
			method, payload := "", ""
			if len(args) > 0 {
				method = args[0].String()
			}
			if len(args) > 1 {
				payload = args[1].String()
			}
			return app.Reply(method, payload)
		}))
		api.Set("editedProject", js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) != 4 || !args[0].InstanceOf(g.Get("Uint8Array")) || args[0].Length() > 64<<20 {
				return map[string]any{"error": "invalid project archive"}
			}
			data := make([]byte, args[0].Length())
			js.CopyBytesToGo(data, args[0])
			archive, err := docsview.EditedTryProject(data, args[1].String(), args[2].String(), args[3].String())
			if err != nil {
				return map[string]any{"error": err.Error()}
			}
			out := g.Get("Uint8Array").New(len(archive))
			js.CopyBytesToJS(out, archive)
			return out
		}))
		go app.Run()
	}
	g.Set("aegoDocs", api)
	if ready := g.Get("aegoDocsReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}
