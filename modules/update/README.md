# Application updates

Let a game query the update service and display the result in its own UI.

[`update.New()`](module.go) registers as `update`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [native implementation](update_native.go) and [browser implementation](update_js.go) share the [script interface](script.go). Browser games report that no native update is available.

## Example

Run the browser service test to see what a game receives when it checks for a new version. Hide the installer action when no update is available.

[Update API](res/docs/api.md) · [Platform tests](browser_test.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/update -run '^TestBrowserHasNothingToUpdate$'
```

[All modules](../README.md)
