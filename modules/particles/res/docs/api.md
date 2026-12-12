---
id: aego/particles
summary: Enable or disable decorative particles for the current Play world.
---

Use the session setting to compare the same route with and without the effects.

Call `particles.PreviewReducedMotion(true)` to try the emitter’s Hide or Reduce policy in the current world. Passing false restores the user’s preference. This preview lasts for the lifetime of the world.

## Example

```aes check
package demo

import "aego/particles"

script Effects {
    func Ready() {
        particles.SetEnabled(true)
    }
}
```
