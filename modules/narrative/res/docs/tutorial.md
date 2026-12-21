---
id: first-story
title: From a radio call to a cutscene
icon: file.sequence
group: gameplay
order: 47
search_names: [story, Last Signal, dialogue, cutscene, voice, video, recording]
---

# From a radio call to a cutscene

Build a small scene where Mira asks you to restore power. One reply leaves the door sealed. The other plays a shot of the station and awards five coins. You will change the time the door opens and compare playing the scene with skipping it.

Use the **original project** download in the [dialogue lesson](ref:aego/dialogue) for the artwork, translated lines, recordings and two scripts. Unpack it outside your new project. Keep the original files for comparison.

## Start with a 2D scene

1. Create a 2D project called `beacon` with `aego new beacon --template 2d`. Close the project before copying files.
2. Copy the contents of `assets` and the whole `scripts/radio` directory from the download into the same locations in `beacon`. Include the hidden and visible `.meta` files. Copy `scenes/yard.aescene` and its metadata. In that scene change `signal.radio.Cart` to `beacon.radio.Cart`.
3. In the new `project.aego`, replace the `input` block with the one from the download and copy the `audio.mixer` block alongside it. Keep the new module name and main scene ID. In **Project Settings → Window** enable **Allow local game recording** and **Web touch without virtual gamepad**. This keeps the virtual controls clear of the call buttons. Save.
4. Open `scenes/main.aescene`. On **Camera** use Zoom 48, Mask 1, Fit Virtual, 960 × 540 and Clear Color `#0a141dff`. Create a second camera named **Airlock** at the origin with the same framing, Mask 2, Clear Color `#0b1b27ff` and Active off.
5. Move the starter sprite under Airlock and rename it **Operator**. Select the **relief** region of `mira.png`. Set position to (−3.8, 0.15), size to (3.44, 3.44), tint to white, render layer to 1 and order to 3. The second camera sees this layer. Toggle the two cameras to check the framing and then restore their Active flags.

Add four more children directly under Airlock. Use the built-in white sprite on render layer 1. The order controls which parts of the gate cover the light.

| Node | Position | Size | Tint | Order |
| --- | --- | --- | --- | --- |
| Handle | (−0.66, 0.5) | 0.25 × 1.25 | `#63e2ceff` | 0 |
| Outer frame | (3, 0) | 3.08 × 4.5 | `#142a39ff` | 0 |
| Signal inside | (3, 0) | 2.4 × 3.9 | `#55ead1ff` | 2 |
| Door | (3, 0) | 2.5 × 4 | `#276174ff` | 3 |

On **Door** add a static Body 2D and a Box Collider 2D of size 2.5 × 4. Disable Door briefly to check that the turquoise light appears, then enable it again. The Receiver script will disable Door and its collision together.

## Wire the call

Drag `assets/receiver.aeui` into the scene as a top-level node. Name it **Receiver** and set **UI Root → Player** to −1 for a [shared screen](ref:game-screens). Add **Scene Instance** to the node. Assign the yard scene, instance ID `east`, loading on demand and Keep Loaded. Add the **Receiver** script. Bind these fields in the Inspector.

| Field | Selection |
| --- | --- |
| Contact | `assets/operator.aedialogue` |
| Repairs | `assets/relays.aedialogue` |
| Score | `assets/music/station.aedata` |
| Approach | `assets/approach.aesequence` |
| Opening | `assets/airlock.aesequence` |
| Desk, Airlock | Camera, Airlock |
| Operator, Door, Handle | The matching children of Airlock |

Leave **Lesson** empty. Save the scene. In Play choose **Answer**, reveal the line and continue. Save at the two replies. Decline the request, load the slot and accept instead. Stop Play before editing.

## Change the conversation

In `radio.aeloc`, edit the English and Russian translations of `radio.request`. Keep its key. The old voice recording still contains the original words. Restore the text before comparing the supplied takes or record both translations again. In the operator graph select the **power** line. In **Recordings**, listen to **studio** and select its name for English. Leave **radio** active for Russian. Change language during the call and press **Replay** to hear the other version.

Open **Talk to Mira** in the repairs graph. Select the **release** reply. Set its enabled condition to **All** with two comparisons. The variable `status` must equal `Ready` and `relayMask` must equal 3. Set the reason key to `radio.locked`. In the route tester start at `talk` with mask 1. Check the unavailable reply. Try mask 3 and status Ready. Follow the enabled reply to **Record decision**. When both relays are ready, calling Mira starts **Approach**. The shot pauses at the question, even if you skip ahead. `OnDialogue` passes your answer to the sequence. Only the **Opening** outcome starts the eight-second door sequence. The script binds the actors, camera and screen before playback.

## Retiming the shot

Open the [sequence](ref:aego/sequence). The **Cut** track selects the shot. **Lever** rotates Handle, **Face** changes Mira’s expression, **Security** feeds the movie to the Feed image and **Log** carries the caption. For a different camera interval, trim one shot and extend its neighbour to the same cut. Use Undo to return to the original framing. In the [video viewer](ref:aego/video) step through `archive.en.mkv` and inspect the matching caption.

Click **openGate** at 2 seconds, choose **gate** and set **Time for the whole group** to `123480000` ticks (1.75 s). Keep the group name. **release** and **gate** must move together. Undo once, redo and save. The reward stays at 6 seconds. In the [music editor](ref:audio) audition **watch**, then **alarm**. Keep the transition from alarm to **calm** on the next bar.

1. Restore only Relay A and call Mira. Read the reason why the door cannot open.
2. Restore B and call Mira again. Press **Skip scene** to reach the question. Save here, then choose **Keep sealed**. The balance stays at 7 and the collision stays active.
3. Load and choose **Open airlock**. The handle turns, the door opens at 1.75 s and the video starts at 2.5 s. After the transition the balance is 12.
4. Repeat from the same save with **Skip scene**. Check the balance and move the cart with A and D. Calling back never pays a second time.

## Record and export

In Game View open **Game recording**, choose **All views**, MKV and game audio. Record the normal route, stop and wait for the file to finish. Import it into Assets, open it and check the first and last frames and Mira’s voice. With audio unavailable, keep captions visible and choose video only. The native viewer accepts MJPEG with optional PCM16 in Matroska. Browser recording depends on WebM support. For a single frame choose PNG.

From the parent directory run these [CLI commands](ref:cli) with the installed export templates.

```sh
aego check beacon
aego export beacon --target host --release --out beacon-desktop
aego export beacon --target web --release --out beacon-web
```

Launch the desktop build from its output directory. Serve the entire web folder over HTTP, click to enable audio and repeat both decisions. Keep an old save and a copy of the project before changing commands or IDs. If a saved sequence is incompatible, restore its original assets or migrate the save explicitly.
