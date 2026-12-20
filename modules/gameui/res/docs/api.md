---
id: aego/ui
summary: Control a mounted game screen and connect it to scene data.
---

Use the [UI Root example](ref:gameui.UIRoot) to try the station. The scene supplies the document, input owner and output. This script uses the Manifest list in examples/ui-coop. Put it on the Console node to populate choices by key. The screen keeps the same selection when Sort moves a row.

```aes check
package demo

import "aego/ui"

script Equipment {
    var last int
    var installed string

    func Ready() {
        screen := ui.Open(node)
        choices := ui.Find(screen, "Manifest")
        if ui.Valid(choices) {
            ui.Put(choices, "panel", "Control panel")
            ui.Put(choices, "wire", "Cable")
            ui.Sort(choices)
        }
    }

    func OnUICommand(sender string, player int, action string, key string, value float, checked bool, sequence int, tick int) {
        if sequence <= last { return }
        last = sequence
        if action == "move" { installed = key }
    }
}
```

Open returns a reference to the configured root. Look up a unique descendant name or a placement ID with Find. Check Valid after closing a screen, changing scenes or replacing an asset. Visible uses the last completed layout. Focus takes a player index from 0 to 3. Close invalidates the screen references.

By default the owner supplies component and script fields. Attach chooses a different model node. SetText, SetNumber and SetFlag set typed parameters. ApplySettings takes true to submit the draft and false to discard it. See [Game screens](ref:game-screens) for binding fields.

A command carries the placement ID, player, action, key or committed text, numeric value, check mark, sequence and fixed tick. Choose one handler for each effect. OnUIAction supplies the action and player. OnUICommand also supplies the typed values captured at confirmation. The sequence increases within a world.

For a control with an action, `scriptEvent=OnUICommand` or `scriptEvent=OnUIAction` selects one script callback. **Both callbacks** removes the field and preserves the original dispatch order, action first and command second. Use a single callback if both functions would trigger the same effect. The choice applies to the fixed tick, leaving Go event routing and data binding unchanged.

## Speech and sound captions

In examples/ui-coop, set the script on the Console node. Enable both caption types in the profile. Reusing an ID replaces the previous cue. Use a duration in seconds or zero to keep the cue until ClearCaption. Player −1 is global. Players 0–3 target their own output.

```aes check
package demo

import "aego/ui"

script Captions {
    func Ready() {
        ui.Subtitle("radio", "AEGO", "station.title", 3.0, -1)
        ui.SoundCaption("latch", "station.latch", 0.0, 0)
    }
    func CloseLatch() {
        ui.ClearCaption("latch")
    }
}
```

In Go, pass sdk.UICaption to GameUI.ShowCaption. Start is a delay in seconds. Unscaled selects presentation time. Args holds translation parameters. Style can override size, colors, alignment, line count and speaker visibility. The queue keeps 32 cues ordered by descending Priority then ascending ID. Check CaptionDrops for overflow. ReserveCaptionHUD takes the fraction of the output height to keep clear at the bottom. ActiveCaption returns the current translated text. Semantics returns the visible tree. SetSpeech accepts a provider of Speak and Stop. Pass nil to detach it.

## Layout and accessibility previews

Use these calls in a settings preview. They affect the current world. Apply the player's confirmed options through the [settings profile](ref:settings).

| Call | Effect |
|---|---|
| `ui.SetMargins(root, left, top, right, bottom)` | Reserves fractions of the safe area inside the owning screen. Pass zeroes to clear. Returns false for an expired handle, a negative fraction or a pair adding up to one or more. |
| `ui.PreviewLanguage(percent, rtl)` | Expands translated literals by 0 to 100 percent and optionally mirrors automatic layouts. Returns false without a game catalog. Restore the current language with `0, false`. |
| `ui.PreviewAccess(contrast, reducedMotion, captions)` | Sets high contrast, reduced motion and both speech and sound captions for the world. Use the previous values when cancelling the preview. |

In the [radio station](ref:gameui.UIRoot), press `M` three times and watch the corners of the nine-slice frame. Press `F` and `P` for a long English bulletin, then `F` again to fit the shorter count. The number keeps its shape. `R` tests right-to-left text. `T` enables a silent radio caption.

## Timed text

Bind a label to a text parameter such as `message`. `ui.TextTarget` finds the unique matching label in a subtree. `ui.TypeLine` resolves a translation, prepares the whole line for layout and returns the reading time in microseconds. Give it an empty argument string or the same JSON arguments as `ui.FormatText`. The last two arguments set the initial rate in graphemes per second and the player whose controls supply action hints. Set the rate to zero to show everything immediately. Valid nonzero rates range from 1 through 240.

```aes check
package demo

import "aego/ui"

script RadioLine {
    var elapsed int
    var duration int

    func Ready() {
        text := ui.TextTarget(ui.Open(node), "message")
        if ui.Valid(text) {
            duration = ui.TypeLine("radio.request", text, "", 34, 0)
        }
    }

    func FixedUpdate(dt float) {
        if elapsed >= duration { return }
        elapsed = elapsed + int(dt * 1000000.0 + 0.5)
        ui.LineTime(ui.TextTarget(ui.Open(node), "message"), elapsed)
    }
}
```

`ui.LineTime` seeks directly in either direction and returns true once the line is complete. For instant reveal, seek to the duration. The first press can finish the line and a separate press can advance the conversation. Rebuild with `ui.TypeLine` after changing the binding or language, then seek to the same fraction of the new duration. A completed line should stay complete.

| Translation fragment | Effect |
|---|---|
| `{@pause=230}` | Wait 230 milliseconds before the next grapheme. The range is 1–60,000 ms. |
| `{@speed=21}` | Show 21 graphemes per second. |
| `{@instant}A and B{@normal}` | Reveal the phrase in one step and return to the initial speed. |
| `{@em}both relays{@/em}` | Underline a phrase without moving the text. |
| `{@br}` | Insert a line break. |
| `{@glyph=RelayA}` | Insert the current binding for RelayA, or its name in brackets if unassigned. |

The catalog validates the directions at import. Double the braces to print a literal command, for instance `{{@br}}`. Named arguments always render as data. Captions, speech and transcript text omit timing controls. A label uses the full line for wrapping and alignment even when only its first few graphemes are visible.

### Schedule a command during playback

`ui.QueueButton(root, action, payload, player)` queues a visible, enabled button within a subtree. Use a unique action, `scriptEvent=OnUICommand` and a nonempty payload bound to the current presentation token. A modal outside the button blocks delivery. A repeated request for a pending button returns false. A changed token or a closed screen cancels delivery.

For example, when the reading interval ends, call `ui.QueueButton(root, "call", string(offer), host)`. Return true means the command is queued. In `OnUICommand`, check the payload and player again before advancing. The input recorder stores the accepted command at its fixed tick. While replaying, live requests return false and the recorded command drives the conversation.

## Speech in the scene

In the UI editor, add a **Notice** and enable **Follow world position** to project the UI Root or its model above a scene object. Give the notice a size, set `open=true`, and use `tooltipDelay` in seconds and `tooltipGap` in UI units. Set **Player** to the owner of the camera viewport. The notice uses the highest priority matching 2D camera, stays inside the safe frame, hides off screen and passes input through. Higher UI Root orders take priority when more than 32 notices compete for one output.

For cinematic subtitles, add a passive label to the same player’s UI Root and choose **Subtitle region** → **Top** or **Bottom**. The editor displays its sample text. Play uses the current localized caption and the label’s frame, font and theme. Use at most one label per region in a document, including nested screens. Higher UI Root orders take precedence. Disabling subtitles hides the label. Player settings and high contrast take priority over authored colors. If the label is missing, hidden or too small, the standard caption area remains available.
