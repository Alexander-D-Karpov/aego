---
id: aego/sequence
summary: Play a timeline, stop at a decision and keep the chosen outcome.
---

Assign a sequence with one required actor role `Mira` and a choice containing `seal`. Put this script and two UI buttons on the same UI Root owner. Give the buttons the actions `skip` and `seal`. Press Skip before the question. Playback waits for your answer. Press Seal to continue.

```aes check
package demo

import "aego/sequence"

script Airlock {
    @export var Timeline AssetRef<Sequence>
    @persist var run int
    var prompt int

    func Ready() {
        run = sequence.Prepare(Timeline, "relay", "first")
        if sequence.Bind(run, "Mira", node) {
            sequence.Play(run)
        } else {
            sequence.Stop(run)
        }
    }

    func OnSequence(id int, token int, phase string, target string) {
        if id == run && phase == "choice" { prompt = token }
    }

    func OnUIAction(action string, player int) {
        if action == "skip" { sequence.Skip(run) }
        if action == "seal" { sequence.Choose(run, prompt, "seal") }
    }
}
```

A node owns one active run. Up to four owners can play at once. Bind every required role before Play. Times are integer ticks at 70,560,000 per second. A clip includes its start and excludes its end. Read Clip and Value to display the current pose without triggering events.

**Saving and retrying.** Persist the run ID. The current request receives a fresh token after loading, so an old button cannot answer it. For an external request, record RequestKey at the destination and call Resolve only after activation. On failure, pass false and use Retry with the new token. Keep the quest and attempt IDs unchanged when retrying a reward. A different timeline revision requires migration of the save.

Skip runs required groups in authored order. Stop cancels playback and keeps committed facts. Pause holds this timeline while other actors continue to play.

### Which clock drives the sequence?

Click the time readout and choose **Playback clock**. The default `game` advances once per simulated step. At 0.25× a one-second shot lasts four seconds of real time. At scale zero the shot holds.

Choose `unscaled` for a shot that should keep moving while a menu holds the game. The root of the source document then has `clock="unscaled"`. The shot follows the world's bounded frame delta. At the next marker or end, `sequence.Phase(run)` returns `pending` until simulation can process the event. Release the menu's pause when it accepts an answer. A long wait at scale zero adds no playback debt. A loading barrier, editor pause and **Pause** on the run all freeze the picture. A single fixed step while the editor is paused advances one step. A nested clip uses its parent's clock. Dragging the preview cursor is independent of both clocks.

## Edit the airlock

Open `examples/last-signal/assets/airlock.aesequence` and select **Press** in the **Lever** track. Move the playhead between 0.5 and 2 seconds. **Curve** shows the rotation in degrees. Use **Key** for exact source ticks, especially for two keys too close together to select on the graph. At a shared boundary you see the first frame of the next clip.

- Click the time display for the cursor, preview range, duration, BPM and frame rate. Enter `24000/1001` for a fractional rate. Zoom under the pointer with the wheel. Use **K** and **M** arrows to jump to keys and markers. Click a marker to edit its values. At a shared time, select its ID first.
- Drag a clip to move it or an edge to trim it. Shift selects several clips. Ctrl drags the source underneath a fixed interval. Ctrl on the right edge changes speed. Alt suspends snapping. Escape cancels the current gesture. **L**, **M** and **S** lock, mute and solo a track.
- To preview in Game View, open the scene and stop Play. Drag the lever node from Hierarchy to the **Lever** header and the camera to **Cut**. Press **Preview**. Scrubbing the scene copy does not collect coins, send load requests or play audio. Select a sound clip and press **Listen** for up to two seconds of source audio at its original speed. Stop releases the preview.

## Reuse a shot

Add a `nested` track, give it a channel and drag another sequence from Assets onto the track. Select the clip and map child roles in **Clip**, for example `Guest=Mira`. Separate pairs with commas. Matching IDs need no entry. Required child roles need required parent roles of the same kind. Bind actors on the parent. A sequence channel itself needs no node.

The path `Intro/Look` selects track `Look` in clip `Intro`. A repeating clip includes the zero-based loop index, as in `Intro/0/Look`. Set the source loop length to the child duration. The parent window controls repetition. Skip stops for unanswered questions and external requests in the child. Stop cancels the whole run. Attempt rewards keep the same receipt across loops of that clip. Each invocation has its own answer. The player accepts eight levels including the root, up to 64 nested questions and 1,024 passes per clip within the total work budget. It rejects cycles, incompatible roles and ambiguous priorities. Changing a linked sequence invalidates a saved playhead.

## Temporary pose and camera tracks

In Last Signal, scrub to 1.25 seconds. **Handle** turns 45° and moves its children. **Operator** plays a separate face animation. At 2 seconds both show the current gameplay pose again. The handle collider stays in place. To change collision, use a confirmed gameplay action.

- Bind an actor to a `pose` track. Key `x`, `y`, `angle` in degrees, `scaleX` or `scaleY`. Coordinates are local to its parent. Use `animClip` for an animation on that actor and its children. Its source offset, speed and loop determine which frame is visible.
- Use a `property` track for `visible`, `alpha`, `SpriteRenderer.flipX`, `SpriteRenderer.flipY`, one of `SpriteRenderer.tint.r/g/b/a` or `SpriteRenderer.size.x/y`. For a switch, set 0 or 1. Switches change halfway through the fade.
- For a `shot`, bind a Camera2D or a VirtualCamera2D. Set `active` to 1 to take the camera. Virtual shots follow the camera's output and use fade times to blend from and back to gameplay. Key `x`, `y`, `angle` or `zoom` for framing. Keep zoom positive. The gameplay camera continues following its target during the shot.

Higher priority wins on a shared role and property. Explicit channels take precedence over the animation in that run. A more recent run layers over earlier ones. If you cancel the older run first, the newer shot stays in control. Skipping, rewinding and scrubbing never write the temporary pose into the actor's saved transform.

## Forward an animation event

Select an **animClip** and open **Clip → Forward animation events**. The default `off` only poses the actor. The options `gameplay` and `presentation` follow the event mode in the source clip. Use `all` to forward both. Preview-only events stay out of playback. The actor receives the ordinary `OnAnimEvent(id, payload)` callback. Declare custom events in Project Settings → Animation.

Place a Hit event at 0.5 seconds. On a 60 Hz simulation it fires at tick 30 at normal speed or tick 15 at double speed. Move the key to 0.75 seconds and replay at double speed. It fires at tick 23. Splitting a clip at that key keeps one callback. Scrub and Skip do not trigger Hit. Use a required marker group for consequences that must also happen on Skip. A save from a different animation event revision is rejected before the live timeline is replaced.
