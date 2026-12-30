# Dialogue and sequences

Run branching conversations and timed sequences. Track a choice through dialogue, captions, camera cues and saved progress.

[`narrative.New()`](module.go) registers as `narrative`. Include [`script`](../scripting/README.md) in a custom catalog.

The [world service](module.go) coordinates the [dialogue](../../format/dialogue/) and [sequence](../../format/sequence/) formats. [Captions](captions.go) follow the playhead. The [editor](editor/) edits the source tracks and dialogue graphs.

## Example

Run the [two gate choices](../../examples/last-signal/tests/scenarios/) in Last Signal. Opening the gate awards five coins once. Keeping it sealed leaves the balance at seven.

[Dialogue guide](res/docs/tutorial.md) · [Sequencer](res/docs/sequence.md) · [Video](res/docs/video.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/narrative -run '^TestCaptionSeekWithoutAudio$'
```

[All modules](../README.md)
