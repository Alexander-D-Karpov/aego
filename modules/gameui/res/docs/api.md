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
