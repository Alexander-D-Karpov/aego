# Accessibility preferences

Define the player preferences that affect motion, text and captions. Each game system reads the preferences it can apply.

[`accessibility.New()`](accessibility.go) registers as `accessibility`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [setting descriptors](accessibility.go) specify ranges, defaults and scope. The [settings store](../../engine/settings/) resolves the effective values. Camera shake and particle effects handle reduced motion independently.

## Example

Run a camera shake, set `accessibility.screenShake` to zero, then restore it to one. Compare the offset with the base camera pose. The camera should still follow its target.

[Player settings](../../engine/res/docs/settings.md) · [Camera](../camera/README.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/camera -run '^TestShakeFadesAndRespectsReducedMotion$'
```

[All modules](../README.md)
