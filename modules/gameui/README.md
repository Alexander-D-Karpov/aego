# Game UI

Build game screens and route interaction to the correct player. Each UI root selects the document displayed on its node.

[`gameui.New()`](module.go) registers as `gameui`. Include [`input`](../input/README.md) and [`script`](../scripting/README.md) in a custom catalog.

Use [gameui.Of](module.go) to get the world host. [Focus](focus.go), [pointer handling](pointer.go) and [accessibility](access.go) operate on the displayed elements. [Authoring](authoring/) and the [editor](editor/) share the screen model.

## Example

Open [Signal Station](../../examples/ui-coop/). Move focus for one player, then change the language. Check that the other player keeps their own selection and that labels still fit.

[Screens](res/docs/screens.md) · [Script API](res/docs/api.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/gameui -run '^TestSemanticScopeAndSpeech$'
```

[All modules](../README.md)
