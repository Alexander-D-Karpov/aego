# Art documents

Edit layered pixel art, animation frames and cels. The same document model supports the editor and the browser studio.

[`art.New()`](art.go) registers as `art`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [project section](art.go) stores art defaults. A [document session](../../art/document/session.go) owns edits and history. The [studio host](../../tools/artstudio/host/) coordinates open documents and saves.

## Example

Start a stroke, draw over several cells and end the gesture. Undo once to restore the prior pixels. Repeat the gesture and cancel it to check that the history stays unchanged.

[Art Studio guide](../render2d/res/docs/art.md) · [Session tests](../../art/document/session_test.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./art/document -run '^TestSessionGestureHistoryAndRecovery$'
```

[All modules](../README.md)
