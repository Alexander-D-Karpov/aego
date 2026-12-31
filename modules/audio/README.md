# Audio

Play clips, mix buses and position sources in a game world. Use zones to change the mix as a listener moves.

[`audio.New()`](audio.go) registers as `audio`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [world service](audio.go) connects playback to the [audio core](../../audio/). [Spatial calculations](spatial.go) determine the effect of source and listener positions. [Editor tools](editor/) provide previews.

## Example

Place two overlapping zones on the same bus with different priorities. Move the listener across the overlap, save, then reload. Check which zone controls the bus after each change.

[Audio guide](res/docs/audio.md) · [Script API](res/docs/api.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/audio -run '^TestZoneOrderSurvivesSaveAndTeleport$'
```

[All modules](../README.md)
