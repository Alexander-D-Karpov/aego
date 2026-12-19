---
id: time
icon: play.speed
group: gameplay
title: Time
order: 2
---
# Time

![Play mode: pause, step, time scale and the timeline under the Game View](shots/play.png)

Every running game has its own clock. Pausing, stepping and the time scale change how fast it runs, and each kind of code reads the time that fits it.

| Time | What it is |
|---|---|
| Real | wall time between frames, cut to `maxFrameDelta` (0.1 s by default), so a stalled frame or a minimized window cannot make a huge step |
| Game | Real × time scale; 0 while paused. `time.Delta()` and `time.Elapsed()` read it. |
| Fixed | a constant step, `fixedHz` (60 by default). Each full step runs FixedUpdate and physics. At most `maxFixedSteps` (4) run per frame; the rest are dropped and counted in the Profiler as dropped ticks. |
| Editor | the editor's own time; it never pauses with the game |

Each world counts its frames and fixed steps. `time.Frame()` and `time.Tick()` return the same numbers that the profiler and the Event Monitor show.

## Pause, step and scale

- **Pause** stops Game and Fixed time. Rendering, overlays and the editor keep running.
- **Step Frame** runs one Update and the fixed steps the accumulator holds for that frame, zero or one.
- **Step Fixed** runs exactly one fixed step (FixedUpdate, physics, collision events) and no Update.
- **Time Scale** from 0 to 8 changes how much game time passes per real second. The fixed step keeps its length, so physics behaves the same at 0.25 as at 1, only slower.

Time spent paused never piles up: resuming after a long pause runs one ordinary frame.

## Project settings

The `engine` block of `project.aego` sets the limits. A missing field keeps the default.

    engine {
      fixedHz=60.0
      maxFrameDelta=0.1
      maxFixedSteps=4
    }

The Game section of the Profiler shows the requested scale, the fixed simulation speed achieved in the last frame, executed and planned ticks, the step limit and time lost to clamping. With a 60 Hz fixed clock and four steps per frame, a request for 8× reaches 4× at 60 render FPS and 2× at 30 FPS. Set `maxFixedSteps=8` to allow 8× at 60 FPS when the simulation fits the frame budget.

## Systems

A Go system chooses what it does while paused with `Pause` in its `SystemDesc`: `PauseNormal` (stops), `PauseAlways` (runs every frame) or `PauseWhenPaused` (runs only while paused). The pause mode applies to the fixed and update phases; input and rendering always run.

In Go, call `world.Time.RequestHitstop(owner, scale, seconds)` to apply a temporary scale. Keep the returned token to release the effect early. Up to eight requests can overlap. The lowest scale applies until its owner releases it or its real-time duration expires. A zero token means the request was declined. A full set of active requests keeps all eight tokens valid.

Play history records the base speed and the active hitstop tokens for each frame. Seeking across a release or expiry restores the owners, remaining lifetimes and historical speed shown in the toolbar. Requests with different owners can therefore start and end on frames that share a fixed tick.

## Scripts

    @pause("always")
    script PauseMenu {
      func Update(dt float) {
        if input.KeyPressed(input.KeyEscape) {
          time.SetPaused(!time.IsPaused())
        }
      }
    }

- `@pause("normal")` (the default): Update stops while paused.
- `@pause("always")`: Update runs every frame, paused or not, and `dt` is real time. Use it for menus and HUD.
- `@pause("whenPaused")`: Update runs only while paused.

FixedUpdate always follows fixed steps. `yield wait(s)` counts game seconds and stands still while paused; `yield waitUnscaled(s)` counts real seconds and keeps running while paused. `frames(n)` counts game frames, `fixed(n)` counts fixed steps.

## Nested dialogs

Open the [pause menu](ref:game-screens) in **examples/platformer-stable**, then press F10. Closing settings releases only the pause held by settings. Resume releases the menu's pause. A pending gameplay command runs on the next available fixed tick. Keep inventory transfers outside a paused dialog when players need immediate feedback.
