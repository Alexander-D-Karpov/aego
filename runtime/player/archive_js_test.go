package player

import (
	"context"
	"errors"
	"syscall/js"
	"testing"
)

func TestWebArchiveAbort(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var signal js.Value
	receive := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 3 {
			return js.Global().Get("Promise").Call("reject", "missing signal")
		}
		signal = args[2]
		executor := js.FuncOf(func(_ js.Value, callbacks []js.Value) any {
			signal.Call("addEventListener", "abort", callbacks[1])
			cancel()
			return nil
		})
		defer executor.Release()
		return js.Global().Get("Promise").New(executor)
	})
	defer receive.Release()
	r := webArchiveReader{read: receive.Value, size: 4096}
	if n, err := r.ReadAtContext(ctx, make([]byte, 16), 52); n != 0 || !errors.Is(err, context.Canceled) || !signal.Get("aborted").Bool() {
		t.Fatal(n, err, signal)
	}
}

func TestWebPackageBridge(t *testing.T) {
	d, b := splitFixture(t)
	u8 := func(data []byte) js.Value {
		arr := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(arr, data)
		return arr
	}
	items := js.Global().Get("Array").New()
	var counts [2]int
	for i, p := range d.Packages {
		get := js.FuncOf(func(_ js.Value, args []js.Value) any {
			counts[i]++
			at, n := args[0].Int(), args[1].Int()
			return js.Global().Get("Promise").Call("resolve", u8(b.Files[p.Archive][at:at+n]))
		})
		defer get.Release()
		items.Call("push", map[string]any{"read": get, "path": p.Archive, "generation": d.Generation, "size": p.Size})
	}
	page := js.ValueOf(map[string]any{"manifest": u8(b.Manifest), "files": map[string]any{}, "generation": d.Generation, "archives": items})
	input, err := TakeWebBundle(page)
	if err != nil {
		t.Fatal(err)
	}
	_, fs, err := MountBytes(input)
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Unmount("data")
	if counts != [2]int{2, 0} {
		t.Fatal(counts)
	}
	for i, name := range []string{"start", "chapter"} {
		got, err := fs.ReadFile("data://artifacts/" + name)
		if err != nil || string(got) != name || counts[i] != 3 {
			t.Fatalf("read %q %v, calls %v", got, err, counts)
		}
	}
	items.Index(1).Set("generation", "stale")
	if _, err = TakeWebBundle(page); err == nil {
		t.Fatal("mixed generations accepted")
	}
	items.Index(1).Set("generation", d.Generation)
	items.Index(1).Set("path", d.Packages[0].Archive)
	if _, err = TakeWebBundle(page); err == nil {
		t.Fatal("duplicate path accepted")
	}
}
