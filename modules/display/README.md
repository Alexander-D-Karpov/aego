# Display settings

Configure the game window, render resolution and UI scale. Players can adjust the cost of rendering separately from the size of controls.

[`display.New()`](display.go) registers as `display`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [display module](display.go) defines the keys and resolution parser. [Scale calculations](scale.go) apply the chosen settings. The [settings screen](../settings/README.md) manages confirmation and rollback.

## Example

Try a different window resolution and let the confirmation expire. Check that the previous resolution returns. Then change only UI scale and compare the text size.

[Player settings](../../engine/res/docs/settings.md) · [Integration fixture](../../tests/integration/settings_display_test.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./tests/integration -run '^TestSettingsDisplay$'
```

[All modules](../README.md)
