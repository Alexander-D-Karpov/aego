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
