# Built-in modules

Use the [catalog](../app/assembly/builtin/builtin.go) to see which modules an application loads. Each guide links to the registration code, describes a small experiment and includes a focused test to run from the repository root.

For a custom build, use the ID in the table. The navigation packages are part of the tiles integration. See [Extending Aego](../docs/extensions.md) for the registration lifecycle.

| Module | ID | Purpose |
| --- | --- | --- |
| [Accessibility preferences](accessibility/README.md) | `accessibility` | Define the player preferences that affect motion, text and captions. |
| [Animation](animation/README.md) | `animation` | Play individual clips or drive an Animator from a state machine. |
| [Art documents](art/README.md) | `art` | Edit layered pixel art, animation frames and cels. |
| [Audio](audio/README.md) | `audio` | Play clips, mix buses and position sources in a game world. |
| [Camera control](camera/README.md) | `camera` | Select a virtual camera for each output and blend between views. |
| [Typed data assets](dataasset/README.md) | `data` | Store reusable settings in records and tables. |
| [Debug drawing](debug/README.md) | `debug` | Draw temporary guides for positions, directions and shapes. |
| [Display settings](display/README.md) | `display` | Configure the game window, render resolution and UI scale. |
| [Gameplay components](gameplay/README.md) | `gameplay` | Combine movement, damage, state changes and respawns on scene nodes. |
| [Game UI](gameui/README.md) | `gameui` | Build game screens and route interaction to the correct player. |
| [Input actions](input/README.md) | `input` | Map device events to game actions and preserve their order across simulation ticks. |
| [Dialogue and sequences](narrative/README.md) | `narrative` | Run branching conversations and timed sequences. |
| [2D navigation and AI](navigation/README.md) | — | Find paths on a cell grid or across walkable polygons. |
| [Noise profiles](noise/README.md) | `noise` | Sample a deterministic 2D field or a slice of 3D noise. |
| [Particles](particles/README.md) | `particles` | Emit sprites from a point, edge or mask and vary their appearance over time. |
| [2D physics](physics/README.md) | `physics` | Simulate rigid bodies, joints and contacts. |
| [2D rendering](render2d/README.md) | `render2d` | Draw sprites and meshes through 2D cameras. |
| [3D rendering](render3d/README.md) | `render3d` | Render textured meshes through a perspective or orthographic camera. |
| [Saved games](savegame/README.md) | `save` | Save player progress and restore changes to individual level instances. |
| [Aego Script](scripting/README.md) | `script` | Run compiled game scripts and connect their methods to engine events. |
| [Player settings](settings/README.md) | `settings` | Expose settings to players and handle changes to language, display and input preferences. |
| [Spawning and pooling](spawn/README.md) | `spawn` | Create instances from prefabs and reuse them through pools. |
| [Tiles and levels](tiles/README.md) | `tiles` | Build chunked tilemaps, import levels and connect terrain, collision and navigation. |
| [Tweens and timers](tween/README.md) | `tween` | Animate properties, wait for intervals and combine actions into sequences. |
| [Application updates](update/README.md) | `update` | Let a game query the update service and display the result in its own UI. |
