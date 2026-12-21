---
id: aego/video
summary: Play an indexed movie on a Game UI image and control its sound on the Voice bus.
---

Import a Matroska file (.mkv) with independent Motion JPEG pictures and optional mono or stereo PCM16 little-endian audio. Aego accepts a source up to 256 MiB, dimensions up to 4096 × 4096 and sample rates from 8 to 192 kHz. Open the file in Assets to inspect the decoded pictures. Move to a frame with the scrub bar or frame buttons. Set In includes the current frame. Set Out includes that frame and ends at the next presentation timestamp. Choose a poster and save. The settings live in the metadata beside the unchanged movie.

A web export reads the seek table first. With HTTP range support (206), each open clip retains up to four 512 KiB pages of video and sound. Closing the clip cancels its pending request. If the server returns the whole archive (200), the player keeps that download in memory and uses it for later seeks. Enable byte ranges on the host for large games.

Click a thumbnail to jump across the source. For an exact frame, enter its number starting at 1 and press Enter. To preview translated captions in Last Signal, open `airlock.aesequence`, then `archive.en.mkv`. Click **Captions** to cycle through the catalog languages and turn captions off. The viewer reads the active subtitle track for the same screen role in an open sequence. It follows the first matching use of the clip. Looping sections use the first pass.

Save your selection before using **Insert at playhead**. The selected duration must fit into a gap on an unlocked video track. Save the sequence separately to keep the edit. Changing a movie’s In point affects all sequences that reference it.

Add an Image named `Feed` to a UI Root. Choose contain to see the entire picture, cover to fill the area with cropping, or stretch to fit the rectangle. Place playback buttons above the Image. Attach this script to the same root, assign the imported movie and set the button actions to `pause`, `resume`, `half`, `mute` and `stop`.

```aes check
package demo

import "aego/video"

script Monitor {
    @export var Movie AssetRef<Video>
    var playerID int

    func Ready() {
        playerID = video.Play(node, "Feed", Movie)
    }

    func OnUIAction(action string, player int) {
        if action == "pause" { video.Pause(playerID) }
        if action == "resume" { video.Resume(playerID) }
        if action == "half" { video.Seek(playerID, video.Duration(playerID) / 2) }
        if action == "mute" { video.Volume(playerID, 0) }
        if action == "stop" { video.Stop(playerID) }
    }
}
```

The returned ID belongs to the calling node. Check `video.Status` before seeking. Duration and position use integer nanoseconds relative to In. The Out boundary is exclusive. A newer seek replaces the previous request. Use `video.Error` after failure, `video.Retry` to reopen and `video.Release` to free the slot. A world has four playback slots. Volume accepts 0 through 100. The mixer applies Voice settings afterwards. Drift is the signed sound offset in nanoseconds.

To drive playback from a sequence, add a video track, bind its screen role to the UI Root and set Property to `Feed`. Place the playhead with enough free space. In the movie tab select **Insert at playhead**, choose the track and save both documents. The track starts at the movie’s saved In point. A timeline clip uses its own window relative to that point. Skipping the sequence retires the surface and its sound.

In Go use `sdk.NarrativeOf(ctx)` to obtain the world service. Its `PlayVideo`, `VideoState` and `ControlVideo` methods operate on the same owner and player ID.
