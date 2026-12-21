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
