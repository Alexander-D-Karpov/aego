---
id: input
icon: panel.input_devices
group: gameplay
title: Input
order: 1
---
# Input

![Project Settings → Input: actions, bindings and contexts](shots/settings-input.png)

Games read **actions**, not keys. An action has a name, a type and bindings; the same script works with a keyboard and a gamepad.

## Actions

    input version=2 {
      stack=[Gameplay]
      action {
        name=Move
        type=axis1
        bind=["Key.A/Key.D", "Key.Left/Key.Right", "Pad.LeftX"]
      }
      action {
        name=Jump
        type=button
        buffer=0.1
        bind=["Key.Space", "Pad.A"]
      }
      context {
        name=Gameplay
        actions=[Move, Jump]
      }
    }

Types: `button`, `axis1`, `axis2`, `pointer`, `pointerDelta`.

A binding is a control or a composite:

| Form | Example |
|---|---|
| one control | `Key.Space`, `Mouse.Left`, `Pad.A`, `Pad.LT` |
| negative/positive | `Key.A/Key.D` |
| up/down/left/right | `Key.W/Key.S/Key.A/Key.D` |
| stick | `Pad.LeftStick` |
| chord | `Key.Z+Key.S` |

Options follow the control: `invert`, `scale=2`, `deadzone=0.3`.

- Pad buttons: `A B X Y Back Guide Start L3 R3 LB RB DPadUp DPadDown DPadLeft DPadRight`.
- Pad axes: `LeftX LeftY RightX RightY LT RT`.
- `axis2` points Y down, like the 2D world.
- A stick uses a radial dead zone and a single axis an axial one. The default is `deadzone=0.2`.

`interaction` changes when a button fires: `press` (default), `release`, `hold`, `tap`, `doubleTap`, `toggle`. `time` sets the window in seconds.

## Contexts

A context is a named set of actions. The stack decides what is read: higher `priority` first, then the last pushed.

- A context with `consume=true` hides its controls from the contexts below it: a menu with `Back` on Escape stops `Pause` on Escape.
- Switching contexts sends no fake Pressed or Released. `release=true` on a context sends Released for its held actions when it leaves the stack.

## Frames and fixed steps

`Pressed` in `Update` is true for one frame. In `FixedUpdate` it is true in the first fixed step after the press.

- A tap between two fixed steps still gives exactly one `Pressed`, followed by one `Released`.
- `Held` is true in every step of a frame.
- Losing window focus or a gamepad releases every held action in the same step. `input.DeviceChanged()` is true for that frame.

## Scripts

    import "aego/input"

    func FixedUpdate(dt float) {
      x := input.Axis("Move")
      if grounded && input.Buffered("Jump", 0) {
        input.Consume("Jump")
        jump()
      }
    }

| Function | |
|---|---|
| `Pressed Released Held(action) bool` | action state |
| `Axis(action) float` | axis value |
| `Axis2(action) Vec2` | 2D action value |
| `Buffered(action, window) bool`, `Consume(action)` | press buffer |
| `PushContext PopContext SetContext` | context stack |
| `PressedP ReleasedP HeldP AxisP Axis2P(player, action)` | per player |
| `ActiveDevice() int`, `DeviceChanged() bool`, `Glyph(action) string` | devices and hints |
| `BeginRebind(action, slot) bool`, `Rebinding()`, `RebindConflict()`, `ResetBinding`, `ResetBindings`, `SaveBindings` | menus |

`BeginRebind` consumes the captured control until release. Assigning a button to `UISubmit` leaves the current option focused. Press it again to confirm. Escape cancels capture without closing the menu.

Rebinds and look options are player settings: they are saved in the player profile; an old `user://input.aetext` is imported once.

Raw keys (`Down`, `KeyPressed`, `KeyReleased`, `MouseDown`, `MousePressed`, `MousePos`, `MouseWorld`) stay for prototypes. Do not ship with them.

## Players

`players=2` gives each player their own action state.

- Keyboard and mouse belong to player 0.
- A gamepad goes to the first player without a device on its first press.
- In Go, `Assign(player, device)` fixes the mapping.

### Start a local session

In **Project Settings → Input**, set two to four players. Leave the join policy on automatic for first-input assignment. Choose `mixed` for keyboard and mouse at seat 0 with gamepads at the remaining seats, or `pads` for gamepads only. With `title`, every device controls seat 0 on the start screen until the game calls `input.StartLobby("mixed")` or `input.StartLobby("pads")`.

For a shared touch screen, call `input.StartLobby("mixedTouch")` from the title screen. This keeps keyboard and gamepad controls. Until someone is ready, tap once to join seat 0 and again to confirm. A reserved seat takes one extra tap to confirm rejoining. These taps do not press game buttons. Once a player is ready, taps return to the game.

Press **Enter** or **Start** to join. Release it, then press **Space** or **A** to get ready. Only ready players send game actions. The first join owns shared controls. If that player leaves or disconnects, the lowest connected seat takes over. A disconnected seat remains reserved. On the returning pad press Start, choose a seat with Left or Right, then Start again to confirm or B to cancel. The keyboard confirms seat 0 with Enter. A confirmed Leave button calls `input.LeaveP(player)`. Other seat numbers stay fixed.

Read `input.SeatState(p)` and `input.SeatEpoch(p)` to detect changes. Use `input.LobbyNotice()` for the last transition or a full session and `input.RejoinSelection(device)` for the proposed seat. Only use `input.ActiveDeviceP(p)` for the current connection. `input.SetContextP(p, "Inventory")` adds an overlay to that player's context order. Pass an empty string to remove it. `GlyphP` follows the selected device. `RemapP` applies a slot to the current profile with reject, swap or replace conflict handling.

In Go, `sdk.Actions(world)` provides the same operations, including `SetContextsP` for several overlays. Read `Seat(p)` and call `SeatActor` with the stable node ID. In scripts pass the actor node itself.

A save stores seat numbers, state, actor IDs, ownership and layout. During an in-process scene switch the new scene can inherit existing controller leases and bind its own actors. On a fresh load without those leases, reconnect explicitly. Recordings with logical seat changes use `aeinput 4` with separate frame and tick tracks. Versions 1–3 remain readable.

## Recording and tests

    s := sdk.Actions(world)
    s.Inject(40, "Jump", 1)
    s.Inject(43, "Jump", 0)
    s.Record(input.RecordMeta{Project: "mygame", FixedHz: 60})
    data := s.StopRecording()
    s.Replay(data)

New `.aeinput` recordings store the action values, presses and releases seen by each fixed tick. A jump pressed on tick 50 replays on tick 50 even when the display runs at 30 or 144 FPS. The simulation must use the original fixed rate. Frame consumers, including menus, read a separate render-frame track. Existing `aeinput 1` recordings retain their original frame timing.

When a project uses `Pause` as its menu shortcut, the document menu also responds to recorded `Pause` presses in `aeinput 1` and `aeinput 2`. Declaring `UIMenu` disables this fallback. Recordings with UI command tracks apply their recorded commands directly, so playback never interprets the same gesture twice.

## Actions from modules

A module adds its own actions and contexts without importing the input module:

    sdk.ProvideInputActions(r, sdk.InputActionSet{
      Actions:  []sdk.InputAction{{Name: "Kick", Type: "button", Bindings: []string{"Key.K", "Pad.Y"}}},
      Contexts: []sdk.InputContext{{Name: "Combat", Actions: []string{"Kick"}, Default: true}},
    })

How module actions combine with the project:

- A project action or context with the same name wins.
- A context marked `Default` joins the start stack.
- Module actions do not appear on the settings page; the project file shows only what it declares.

## Editor

- **Project Settings → Input** edits actions, bindings, contexts and the start stack. To capture a control, click it, then press a key, a mouse button (not the left one), a pad button or move a stick; Escape cancels. Controls bound to two actions of one context are red, and the tooltip names the other action.
- **Input Devices** lists keyboard, mouse and gamepads, shows live action values during Play, and has a virtual gamepad: buttons and two sticks you drag with the mouse.
- **Input Focus** shows the context stack and, for every action, the context it was read through and the consuming context that blocked it.

In the editor, Escape goes to the game, so pause menus work in Play. **Shift+Esc** or a click outside the Game View returns input to the editor; the binding is the command Release Game Input and can be changed in the keymap.

`Inject(0, action, v)` applies on the next frame. Use it while game time is paused or scaled to 0, when fixed steps do not advance.

## Menu controls

[Game screens](ref:game-screens) receive navigation before gameplay. Bind UIMenu to a button or keep the existing Pause action. The screen uses Pause when UIMenu is absent. Remove any script that also opens a menu on that press. UI confirmation consumes its button until release.

In **examples/ui-coop** use Enter and Space for player one. With a connected pad, press Start and then A to join and get ready. The player keeps the same seat after reconnecting and confirming the reservation.
