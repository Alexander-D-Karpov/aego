# Player settings

Expose settings to players and handle changes to language, display and input preferences.

[`settings.New()`](module.go) registers as `settings`. Include [`input`](../input/README.md) in a custom catalog.

The [settings store](../../engine/settings/) owns the values. The [view](view.go) exposes controls and [script bindings](script.go) let a game change preferences.

## Example

Try a display change and hide the game before confirming it. On return, check that the old display settings are active.

[Settings API](res/docs/api.md) · [Display](../display/README.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/settings -run '^TestVisibilityRevertsDisplayTrialBeforeDispatch$'
```

[All modules](../README.md)
