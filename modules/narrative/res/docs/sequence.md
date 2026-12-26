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

A node owns one active run. Up to four owners can play at once. Bind every required role before Play. You can reuse the same sequence with different actors in each scene. A missing required target prevents the run from starting. Unloading it cancels the run at the next fixed boundary. An optional actor can leave without interrupting the other tracks. Times are integer ticks at 70,560,000 per second. A clip includes its start and excludes its end. Read Clip and Value to display the current pose without triggering events.

### Saving and retrying

Persist the run ID. The current request receives a fresh token after loading, so an old button cannot answer it. For an external request, record `RequestKey` at the destination and call `Resolve` only after activation. On failure, pass `false` and use `Retry` with the new token. Keep the quest and attempt IDs unchanged when retrying a reward.

Save section v2 follows marker IDs and selected answer IDs, including questions in nested clips. You can reorder answers and move markers while keeping the same event order, commands and bindings. A waiting playhead follows the prompt. During playback it keeps its time within the interval between the last processed and next pending markers. Moving a paid reward past that time never issues it again.

Changing the reward, removing an answer or cutting an event out of a nested clip requires a migration. Older v1 slots require the original sequence revision.

Skip runs required groups in authored order. Stop cancels playback and keeps committed facts. Pause holds this timeline while other actors continue to play.

### Which clock drives the sequence?

Click the time readout and choose **Playback clock**. The default `game` advances once per simulated step. At 0.25× a one-second shot lasts four seconds of real time. At scale zero the shot holds.

Choose `unscaled` for a shot that should keep moving while a menu holds the game. The root of the source document then has `clock="unscaled"`. The shot follows the world's bounded frame delta. At the next marker or end, `sequence.Phase(run)` returns `pending` until simulation can process the event. Release the menu's pause when it accepts an answer. A long wait at scale zero adds no playback debt. A loading barrier, editor pause and **Pause** on the run all freeze the picture. A single fixed step while the editor is paused advances one step. A nested clip uses its parent's clock. Dragging the preview cursor is independent of both clocks.

## Edit the airlock

Open `examples/last-signal/assets/airlock.aesequence` and select **Press** in the **Lever** track. Move the playhead between 0.5 and 2 seconds. **Curve** shows the rotation in degrees. Use **Key** for exact source ticks, especially for two keys too close together to select on the graph. At a shared boundary you see the first frame of the next clip.

- Click the time display for the cursor, preview range, duration, BPM and frame rate. Enter `24000/1001` for a fractional rate. Zoom under the pointer with the wheel. Use **K** and **M** arrows to jump to keys and markers. Click a marker to edit its values. At a shared time, select its ID first.
- Drag a clip to move it or an edge to trim it. Shift selects several clips. Ctrl drags the source underneath a fixed interval. Ctrl on the right edge changes speed. Alt suspends snapping. Escape cancels the current gesture. **L**, **M** and **S** lock, mute and solo a track.
- To preview in Game View, open the scene and stop Play. Drag the lever node from Hierarchy to the **Lever** header and the camera to **Cut**. Press **Preview**. Scrubbing the scene copy does not collect coins, send load requests or play audio. Select a sound clip and press **Listen** for up to two seconds of source audio at its original speed. Stop releases the preview.

## Talk to the scout

In `examples/platformer-stable`, wait until the player lands at the entrance. Press E or Y on a gamepad to talk to the scout. The camera moves in for 2.5 seconds. Press the same button to skip, or wait for the wide shot to return. Walking past the scout leaves the route unchanged.

Edit `assets/briefing.aesequence` to adjust the zoom keys on Close and the subtitle window on Line. The player script uses `sequence.CaptionKey(film, "Line")` to fetch the localization key from the active clip. Outside that window the result is empty. The HUD translates the key in the current language. Pause with Escape, or save with F5 and restore the shot with F9.

## Reuse a shot

Add a `nested` track, give it a channel and drag another sequence from Assets onto the track. Select the clip and map child roles in **Clip**, for example `Guest=Mira`. Separate pairs with commas. Matching IDs need no entry. Required child roles need required parent roles of the same kind. Bind actors on the parent. A sequence channel itself needs no node.

The path `Intro/Look` selects track `Look` in clip `Intro`. A repeating clip includes the zero-based loop index, as in `Intro/0/Look`. Set the source loop length to the child duration. The parent window controls repetition. Skip stops for unanswered questions and external requests in the child. Stop cancels the whole run. Attempt rewards keep the same receipt across loops of that clip. Each invocation has its own answer. The player accepts eight levels including the root, up to 64 nested questions and 1,024 passes per clip within the total work budget. It rejects cycles, incompatible roles and ambiguous priorities. Changing a linked sequence invalidates a saved playhead.

## Mix dialogue and music

Bind a **voice** track to a screen role. For **music** or **sound**, bind a bus role to a scene node. A clip can name a mixer bus or use the project's default for that track type. Set a fixed pan from −1 (left) to 1 (right) or set it to zero and enable spatial tracking to follow the bound node. Use source In to trim the recording. Gain keys combine with fade in and fade out.

In Last Signal, select **Blackout** on **Security**. Keep the embedded sound muted (`muteVideo=true`) while **Report** plays the localized voice. For a version with the original soundtrack, mute **Report** and enable the embedded sound. The text on **Log** follows the current language. A playing voice keeps its take until the cut.

The runtime follows up to 32 active track sounds. The combined clip and clock speed must be between 0.25× and 4× for playback. After a seek the mixer starts at the new source time. It corrects drift of 60 ms or more, allowing for faster playback. A range export uses clip pan and gain. Spatial attenuation and effects from the live mixer are outside this offline mix.

## Temporary pose and camera tracks

In Last Signal, scrub to 1.25 seconds. **Handle** turns 45° and moves its children. **Operator** plays a separate face animation. At 2 seconds both show the current gameplay pose again. The handle collider stays in place. To change collision, use a confirmed gameplay action.

- Bind an actor to a `pose` track. Key `x`, `y`, `angle` in degrees, `scaleX` or `scaleY`. Coordinates are local to its parent. Use `animClip` for an animation on that actor and its children. Its source offset, speed and loop determine which frame is visible.
- Use a `property` track for `visible`, `alpha`, `SpriteRenderer.flipX`, `SpriteRenderer.flipY`, one of `SpriteRenderer.tint.r/g/b/a` or `SpriteRenderer.size.x/y`. For a switch, set 0 or 1. Switches change halfway through the fade.
- For a `shot`, bind a Camera2D or a VirtualCamera2D. Set `active` to 1 to take the camera. Virtual shots follow the camera's output and use fade times to blend from and back to gameplay. Key `x`, `y`, `angle` or `zoom` for framing. Keep zoom positive. The gameplay camera continues following its target during the shot.

Higher priority wins on a shared role and property. Explicit channels take precedence over the animation in that run. A more recent run layers over earlier ones. If you cancel the older run first, the newer shot stays in control. Skipping, rewinding and scrubbing never write the temporary pose into the actor's saved transform.

## Forward an animation event

Select an **animClip** and open **Clip → Forward animation events**. The default `off` only poses the actor. The options `gameplay` and `presentation` follow the event mode in the source clip. Use `all` to forward both. Preview-only events stay out of playback. The actor receives the ordinary `OnAnimEvent(id, payload)` callback. Declare custom events in Project Settings → Animation.

Place a Hit event at 0.5 seconds. On a 60 Hz simulation it fires at tick 30 at normal speed or tick 15 at double speed. Move the key to 0.75 seconds and replay at double speed. It fires at tick 23. Splitting a clip at that key keeps one callback. Scrub and Skip do not trigger Hit. Use a required marker group for consequences that must also happen on Skip. A save from a different animation event revision is rejected before the live timeline is replaced.

## Save a shot or a route

For a screenshot or a live recording, start Play. Open **Game recording** in Game View using the movie camera icon. Select **All views** for a split screen or a numbered camera for one viewport. Choose the output size, frame rate and time limit. Toggle HUD and captions separately. Use the still camera for a PNG or the red dot for a movie. Pausing the recorder cuts an interval from both tracks while play continues. Pausing the game records the menu and any sound that remains audible. Resizing the view keeps the output size and adds black bars when needed.

For a repeatable cut, stop Play and leave the source scene open. Set In and Out on the timeline. Choose **Export range** and enter a size and a rate such as `30000/1001`. Out is exclusive. Bind roles to nodes in the scene and choose the reply ID for each question on the route. An unanswered question stops export. In Last Signal try `open` and `seal` at the airlock. See the project's README for the role paths. The export runs in a separate world. A leading `!` in a visibility binding shows a node when the corresponding flag is false.

Choose MKV for a movie or PNG for a folder with numbered pictures, `frames.csv` and an optional `soundtrack.wav`. The offline mix uses the sequence's sound, music, voice and video sources at 48 kHz stereo. It does not record unrelated game sounds or the desktop. Leave the output folder empty to use `.aego/captures`. Select **Open result** after the writer finishes.

## Record an exported game

Enable recording in the project window settings before export. Files contain the final game image including its visible UI. Native movies use MJPEG and optional stereo PCM. Live capture takes the final game mix after volume and mute. Missing audio blocks become silence. A full queue drops late pictures and keeps the audio clock running. Use range export when every frame matters.

On desktop, start the exported executable with `--record airlock.mkv --record-seconds 10 --record-fps 30`. Add `--record-no-audio` for video only. Use a new name ending in `.png` for a still. Existing files are protected. Add `--quit-after-record` to exit and print statistics once the file is closed. A native Go host can call `StartCapture`, `CaptureStatus`, `PauseCapture`, `StopCapture` and `CancelCapture` on the game thread. Wait for `Done` and check `Err` before using a file.

In a browser, enable game audio and wait for playback to begin. To record video only, clear **Sound**. Open the recording panel, select **Record**, then **Finish** and **Save WEBM**. The browser must support recording WebM. PNG remains available on browsers without an encoder.

Start `aegoRecording.start({width:1280,height:720,fps:30,seconds:10,audio:true})` or `aegoRecording.snapshot()` from a user gesture. The same object exposes `status()`, `pause()`, `resume()`, `stop()` and `cancel()`.

Hiding the tab pauses recording. A manual pause stays in effect when you return. The recorder limits each clip to 180 seconds and 96 MiB. Download the result before leaving the page or finishing another recording.

The browser can omit pictures beyond the missed submissions counted by the player. When the browser assigns the same millisecond to consecutive frames of a WebM track, the player moves the later frame to the next available millisecond before download.

## Inspect a paused scene

In Play, open Profiler → Story and video. At a question, check which player owns the line and how many answers are available. Compare the current node, step and voice language before and after handing control to another player. Changing the text language keeps the current take until it ends or you restart it.

For a sequence, check the next wait and the last command group. A receipt means the action was applied. The search covers up to 256 markers in each direction and flags a partial result. Reading the panel never advances playback. If a movie falls behind, compare its decode time, skipped frames and audio drift. In the audio section, check the next music section and the peak level on its bus. During desktop capture, Game recording shows frame readback and JPEG encoding times separately.

In Game View, turn on Overlays and Camera Frames. The camera icon identifies the live output and its virtual camera. The sequence icon names the last contributing shot, including during a blend. These labels stay out of gameplay recordings.

## Wait for a conversation

Add a **request** marker. In the dialogue list choose a graph, then set **Target** to the entry’s stable ID. Renaming the entry’s display name leaves the link intact. The marker carries a dialogue icon. Keep the default **No linked wait** for an unrelated external request.

In `examples/story-relay/screening.aes`, player 0 starts the film. Its marker opens the graph at `guest` for player 1. The film stays at that marker until the guest finishes. A player who is already speaking cannot accept a second conversation. Loading a save renews the marker token. Read `sequence.DialogueRun` before starting the conversation to recover an existing run.

```aes check
package demo

import "aego/sequence"

script Request {
    var guest int
    func OnSequence(id int, token int, phase string, target string) {
        if phase != "request" || target != "guest" { return }
        guest = sequence.DialogueRun(id, token)
        if guest == 0 { guest = sequence.StartDialogue(id, token, 1) }
        if guest == 0 { sequence.Resolve(id, token, false) }
    }
}
```

Use the named ending to call `sequence.Resolve` after the conversation. A failed request allows Retry. Stop cancels a linked child still waiting for a reply. Changing the example’s target to `main` would make the conversation wait on its own film. The editor and project checker identify the marker and action in that cycle. Break the cycle by choosing a different entry. A chain can visit up to eight blocking timelines.
