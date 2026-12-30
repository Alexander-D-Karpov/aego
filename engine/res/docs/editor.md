---
id: editor
icon: panel.inspector
group: editor
title: Editor
order: 1
---
# Editor

The editor is where you build scenes, write scripts and run the game. This page tours its parts: workspaces, the theme, editing many nodes, Play and the tools that watch a running game.

![The Design workspace: Hierarchy, Scene View, Inspector, Assets and Console](shots/editor.png)

## Workspaces and layout

A workspace is a named layout: which panels are docked where and whether the toolbar is shown. The editor ships with four.

![The Programming workspace with the central editor and its tools](shots/workspace-programming.png)

| Workspace | For | Default panels |
|---|---|---|
| Design | building scenes | Scene and Game in the center, Hierarchy and Assets on the left, Inspector on the right |
| Programming | writing scripts | On first use, the current script stays in front. With no scripts open, Docs takes its place. The bottom tabs include Problems, Console, Find, Profiler and Crash Reports. Agent and Watch are on the right |
| Art | sprites and levels | Scene and Game in the center, Inspector on the right, Animation and Animator below |
| Audio | sound work | Game and Scene in the center, Assets on the left, Inspector on the right, Mixer and Console below |

- Switch with the selector at the right of the toolbar, or with `Ctrl+1` … `Ctrl+4` from any panel, the code editor included.
- Rearrange panels freely. Every workspace remembers its own layout. Documents, the selection and Play are shared between workspaces.
- **Window → Save as Workspace…** keeps the current layout under a new name. You can rename and delete your own workspaces. The built-in ones can only be reset, with **Window → Reset Layout**.
- Modules can add workspaces of their own.

### Maximize and full screen

- `Shift+Space`, a double click on a tab or **Maximize** in the tab menu fills the window with one panel. Repeat to bring the layout back.
- `F11` runs the game in full screen, with all input going to the game. `Shift+Esc` returns input to the editor and leaves full screen while the game keeps running. Stop leaves it too.
- **Zen Mode** in the command palette gives the active script the whole window.

### Undo History

**Window → Undo History** lists the edits of the active scene, one row per action. Click a row to undo or redo up to it. During Play the list shows the Play history, which is dropped on Stop.

## Theme

Choose **System**, **Dark**, **Light** or **High contrast** in **Window → Theme**, the command palette or the launcher. The editor remembers your choice across projects. System follows the OS and defaults to dark when the OS has no preference.

![The Design workspace in the light theme](shots/editor-light.png)

- **High contrast** brightens text, line numbers, comments and borders on a dark background. Switch themes during Play to compare them at the same breakpoint.
- Scene View adapts its background and grid. The game and exported artwork keep their original colours.
- Set `AEGO_EDITOR_THEME=system|dark|light|contrast` to override the theme for one session.

## Projects, scenes and previews

The launcher has three tabs:

- **Recent** shows your projects with a picture of their startup scene.
- **New Project** shows the templates with a preview and the files they contain. Pick a name, a folder, a module path and the workspace the editor opens with.
- **Examples** copies one of the engine examples into a folder of your choice.

The **Scenes** panel lists every scene of the project with a preview. The startup scene carries a play mark. Right-click a scene to open it, make it the startup scene, rename, duplicate or delete it, or show it in Assets.

Assets shows a preview for every file: textures on a checkerboard, scenes and prefabs as small renders, scripts with their first lines and data assets with their type. The **S M L** buttons change the tile size. Previews are rebuilt when the file or anything it uses changes.

## Editing many nodes

Select several nodes and the Inspector shows the components they share. A field whose values differ shows "—"; hover its name to see the values. A change goes to every selected node as one Undo step. Clicking, typing or pasting on more than ten nodes asks first.

Component menus copy and paste values, and the Node card copies all components at once. Pasting onto a node without the component adds it.

### Presets

**Save as Preset…** in a component or script menu writes `assets/presets/<name>.aepreset`. **Apply Preset** lists the presets of that type and applies one to every selected node.

### Reset

Right-click a field and pick **Reset to Default**, or **Reset to Prefab Value** on a prefab override. Data assets with a base offer **Reset to Base Value**.

### Lock

The padlock at the top of the Inspector keeps it on the current nodes while you select others.

### Favorites

Add assets from their menu, nodes from the Hierarchy menu and actions with `Ctrl+D` in the command palette. Favorites show in the Favorites panel and first in the palette.

### Selection history

`Alt+←` and `Alt+→` step through earlier selections, switching scenes when needed.

### Isolation

`Shift+H` shows only the selected nodes and their children in the Scene View. Press it again, or pick **Show All**, to leave.

## Keeping Play changes

When you stop Play after changing values in the Inspector or with a gizmo, the editor lists those changes, already checked. Each one shows the value you set, even if the game moved the node afterwards. Stopping without edits shows nothing.

- **Show all differences** adds everything else the game changed, such as positions and counters. These rows start unchecked and are marked "from gameplay". The editor remembers this choice.
- **Apply to scene** copies the checked values into the scene as one Undo step.
- **Play → Never Show Play Changes** turns the list off; **Always Show Play Changes** shows it after every stop.

## Assets and project health

### Find References

**Find References** (`Shift+F12` or the asset menu) lists every scene, prefab and data asset, and the project file, that use an asset, with the node, component and field. Click a line to open it. **Dependencies** shows what the selected asset uses. Follow the arrow beside a file to inspect it. Back restores your search and scroll position. Paths appear first. The search also picks up field names as the editor reads each file.

In Code, open the three-dot menu and choose **File Dependencies**. For an `.aes` file, this shows the prefabs used by `scene.PrefabOr`. A literal filename points to one prefab. If the script chooses the name at runtime, the list marks candidates in the specified folder. The fallback is a separate reference. Click a prefab name to open it or a line beneath it to jump to the argument in Code. Both tabs follow unsaved changes and Undo after analysis finishes.

If several lines in a dialogue share a recording, expand the dialogue in **References**. Search by line name or language. Click a take to open its field in Code. The heading opens the dialogue editor. Each use has its own row, even on a branch you have never played. A shared recording contributes its stored bytes once to the build.

When the same asset appears again along a chain, the row is marked **Cycle**. Follow it to return to the earlier view with its search and scroll position intact.

From the project directory, run `aego refs find scripts/choose/choose.aes --requires` with the path to your script. To trace a prefab back to the call, use `aego refs find prefabs/start.aeprefab`. The standalone CLI reads saved files. A folder ending in `/` marks a possible runtime choice. Review the lookup in Code before replacing or deleting a candidate. Press **F12** on the folder string to see the candidates. Clear the search field to see the fallback and other dependencies.

When you delete assets, the confirmation lists affected files and the size of the sources and metadata. Use **Show References** to inspect the calls. Undo restores the files with their IDs. In the CLI, preview with `aego asset delete <asset> --dry-run --json`. Pass the returned revision with `--revision` when applying. The CLI keeps copies in `.aego/recovery`.

Right-click an asset field in the Inspector or a diagnostic with an asset ID in Problems and choose **Find References**. After export, the row below the ID shows the build target, profile, package and stored size. Hover over it for the shortest path from a root in that build. Click to go to the asset in the report. The tabs below show references in your current project, including unsaved changes.

- **Replace with…** points every reference at another asset of the same kind.
- **Clear References** sets them to None.

Open documents change through Undo. Files that are not open are rewritten on disk, and their originals are kept in `.aego/recovery/`.

### Safe Delete

Deleting an asset that is still used lists what uses it. Show the references to replace them first, delete anyway, which leaves the references missing, or cancel.

### Missing References

**Missing References** lists references to assets that no longer exist, grouped by asset, with the path each one had. Use the suggested asset with the same name, pick another, or clear the reference. Missing node references inside scenes and prefabs can be selected or cleared. References that scripts make by a string path are not found.

### Batch Rename

**Batch Rename** works on several assets (asset menu) or nodes (Hierarchy menu). It takes a pattern with `{name}`, `{n}`, `{n:03}`, `{parent}` and `{ext}`, find and replace (optionally with a regular expression) and case. The preview marks names that clash. Renamed assets keep their ids, so nothing that uses them breaks.

### Diff

**Compare with HEAD** in the menu of a scene, prefab or data asset shows what changed since the last commit, or since an earlier commit you pick. It lists added, removed, moved and renamed nodes, components and fields. Click a node change to select the node. The project must be in a git repository.

### Tasks

Imports, previews, reference updates, diffs and checks run in the background. The status bar shows how many are running. Click it for the Tasks panel, where you can cancel a task and read the error of a failed one.

### Project Health

**Project Health** checks import errors, problems, missing references, unused assets, scenes nothing loads, names that differ only in case, textures larger than 4096 px, scenes without a camera and, when `project.aego` has an `art` palette, pixel-art sprites drawn in other colors. Every scene, prefab and script, the startup scene and `assets/presets` count as used. The panel also shows how long the current scene took to open, its node count and how many of its assets are missing.

## Scripts during Play

![A script open in the code editor next to the scene](shots/script.png)

The **…** menu in a Code tab uses the cursor in that view. Scroll or use the arrow keys to choose a developer tool. Enter runs it and Escape returns to the code.

Press **F1** on an API name or a setting to read its reference. On a blank line, F1 opens the guide for the current task. In a test or scenario, it opens the testing guide. You can also choose **Developer Guide** from **…** or press **Ctrl+Shift+P** and type `?debug a recorded game`. The question mark limits results to guides. Press **F1** or click a result to read it. Use the back and forward arrows in Documentation to return to a section.

With **File → Autosave Scripts** on, the default, a script is saved a second after you stop typing and when the editor loses focus. Each save that compiles is loaded into the running game at the next frame. A save that does not compile leaves the running code as it was.

- While a script package has errors, a banner over the Scene View and the Game View says how many and where. Click it to open the first error. Play cannot start again until the scripts compile.
- The Console reports each reload, with warnings about fields that were reset and scripts that were removed.
- During Play the Profiler shows coroutines and signal emits, and a table of scripts with their calls, time and faults.

[Hot reload](ref:language/hot-reload) explains what survives a reload and how to restart coroutines.

### Test a script before saving

Open `scripts/shared/shared_test.aes` in the platformer example and click the play icon in the file header. To run a single test, click the play icon beside its declaration. The editor runs your selection with the current text of the open scripts. Your files on disk and the running game stay unchanged.

Open **Problems** from the Code toolbar or select **Console**. In the console, filter messages by test name. Use **↑** and **↓** to select a failure, then **Enter** to jump to the failing line. **Home** and **End** jump to the first and last visible issues. **F1** opens the diagnostic reference for a compiler error or this guide for a failed scenario. Edit the line and run the test again.

Click the pass count or choose **… → Show Test Results**. Search by test name, failure message or compiler error. Use the arrow keys to select a result and press Enter to open the line. For a failed script test, press Tab to browse the call stack and Tab again to return to the results. Click the play icon on the right or press Ctrl+Enter (⌘+Enter on macOS) to repeat the selected test with the same seed. If the source changes during a run, run it again for fresh locations. Choose **Play → Run Script Tests** for the whole project.

To test keyboard navigation in **Last Signal**, press Shift twice and open `tests/ui/keys.ui.json`. Choose **… → Inspect Scenario Steps** and search for `Answer`. The third step waits up to 30 frames for this text. Change the expected text to `Wrong` and run the file with the play icon. In **Show Test Results**, search for `Wrong`. The game displayed `Answer`. Press Enter to return to the failed check. Restore the text and run the file again. Code uses your open buffers and discards outdated links when you edit the test.

In the **scriptreload** project, press Shift twice and open `single-reward.scenario.json`. Change the expected coin count at tick 12 to 14 and run the file from its header. Open the failure in **Problems** to go to the step that observed 12 coins. Change the expectation back to 12 and rerun. The editor stages the current scenario, scripts and scenes in a temporary project.

Open `tests/scenarios/single-reward.scenario.json` in Code. Choose **… → Inspect Scenario Steps** to read the current buffer without running the game. Search for `Coins`, select a step with the arrow keys and press Enter to jump to its line. You can also start the scenario from this list. A capture or movie selects the renderer automatically.

To check a scene transition, put an assertion on a frame with `phase` set to `after`. Set `withinFrames` to the number of extra frames to wait. For example, frame 15 with a wait of 27 allows a match through frame 42. If the condition still fails, Problems shows `scenario.wait_timeout`. If you see `scenario.frame_limit` while waiting for a tick, check the pause steps and `maxFrames`.

To turn a Play session into a test, open the saved scene `scenes/reward.aescene` in **scriptreload**. Start Play, move right, then pause. On a Code tab choose **… → Create Test from Paused Play**. Set the first tick and the tick to check, enter **Player.Reward.Coins** and confirm the expected value `12`. Choose **Save test and input**. Run the new file in Code or with `aego test --scenario NAME`.

The test starts with the scene's original seed. The input file includes earlier ticks so the game can reproduce your setup. The first selected tick gets a `start` mark. The check runs after the last selected tick.

You can capture up to 36,000 fixed ticks from one saved scene at normal speed. It keeps gameplay actions and UI buttons without a payload, in their original order on each tick. For text entry, other controls, seat changes or external results, choose an earlier end tick. The editor refuses the whole range if it cannot reproduce a command safely. The test uses current project files, so save your scripts before comparing with the CLI.

Click **Record a scenario clip** beside Run. Choose **After a mark**, select `granted` and set 6 frames. **Run and record** captures frames 13–18, including the pause. Click the count above the code to reveal the movie in your file manager. Use **Last frames on failure** to keep only the lead-up to a failed check. Successful runs in this mode leave no clip.

To render the screenshots specified in the file, choose **… → Run Scenario with Rendering**. During rendering the run button changes to a stop square. Stop discards the pending capture. To repeat the same range and audio settings, click **Stopped → Run again with the same settings**. Changing a test, script or scene during the run also discards its unpublished files. Review the PNG and difference image before accepting a new reference in [the CLI](ref:cli). Recording uses the current tabs and leaves the saved files alone.

Click the count above the scenario to see the seed and the steps that ran. Type `Coins` or `P1 horizontal` to find a check or a player action. Use the arrow keys to pick a step and press Enter to jump to its line. The Run button beside the seed repeats the scenario with the same settings, including the recording mode. Hover over the gutter mark to compare the expected and observed values at that frame and tick. The tick shown for a `before` step is the last completed tick.

For a failed script test, expand the arrow next to its name to inspect the call stack. Select a frame to open its source. Hover over the test name to see its derived seed.

To see what ran at tick 12, choose **Profile Scenario** in the scenario tab’s tools menu. The Profiler opens with the calls ranked by self time. Select a call to open the matching source, then click the timing next to a line to see its cost. Editing the test or script clears the old timings. **Show Play recorder** switches back to the separate Play capture.

### Debug a recorded game

Open **Last Signal** and find `save.SetGlobalInt("arrivals", receipt + 1)` in `scripts/radio/receiver.aes`. Click the gutter to set a breakpoint. Open `tests/scenarios/radio-reward.scenario.json` in Code and choose **… → Debug Scenario**. The recording answers the radio call and skips the sequence. When Code returns to the script, inspect `receipt` in Watch. It starts at zero. Step over the write, then continue. The test checks for one arrival and twelve coins at tick 400.

With no active breakpoint, the debugger stops at the first script statement. **… → Stop Scenario** ends the run. The game uses a snapshot of the open files and temporary save slots. Start a new run to test an edit made during a stop.

To keep a replay of a failed check, run **Run Tests in File** on the recorded scenario. Open the result count and choose **Review Input Recording**. The read-only tab shows the failure location and the decoded commands. Check for private text before clicking **Save ZIP with Input**. This separate archive contains the test location, checksums and complete input file. It omits scripts and saves. Only canonical input files up to 64 KiB can be attached.

To investigate a saved run, reopen the scenario and choose **… → Debug Saved Input**. Code lists matching ZIP files from `.aego/diagnostics` by time, outcome, step and tick. Set a breakpoint in your script, choose a recording and press Enter. The debugger verifies the archive and input, then starts from the beginning using your current scripts, including unsaved changes. You can replay the same input after a fix. Changing the scenario itself or switching engine versions requires a matching recording.

In **Last Signal**, try `tests/scenarios/radio-reward.scenario.json`. Set a breakpoint on the assignment to `arrivals` in `scripts/radio/receiver.aes` with the condition `receipt == 0`. Step over it and continue. At tick 400 the expected balance is 12 coins, including one reward of 5.

To test the other choice, open `tests/scenarios/radio-sealed.scenario.json`. In the same script, set a breakpoint on `sequence.Choose(film, sequence.Token(film), "seal")` with the condition `token > 0`. Run **Debug Scenario**. Check `token` in Watch, step over the call and continue. At tick 400 the gate stays closed, the balance stays at 7 and the reward count is zero.

### Stop on a script statement

In Code, open **…** at the right of a script tab’s header. The menu uses the cursor in that pane, including in split view. Start Play, toggle a breakpoint or open the Profiler here. When execution stops, the menu shows the step commands and their current shortcuts. You can also open Problems, crash reports and Export without closing the script.

Open an `.aes` file and click beside a line number. A filled dot marks a bound breakpoint. A hollow square means the running build has no matching statement. When you set or move a breakpoint in an edited tab, it takes effect after that version loads. Hover over the marker to see its status.

Right-click the gutter to disable a breakpoint or enable **Break on Script Error**. Drag a breakpoint up or down the gutter to move it to the first statement on another line. The condition, log message and interval move with it. The hit count starts over. Press **Shift+F9** at the statement to disable or re-enable a breakpoint without losing these settings. To choose between two statements on one line, put the caret in the statement and press **F9**.

For source stepping, start Play in the editor. Exported bytecode keeps line numbers for error reports. It omits the source text, local names and statement map. A **Go** label in the call stack identifies a native call. **Step Into** follows a script callback if the call has one. Otherwise it stops at the next script statement.

Right-click a breakpoint or press **Ctrl+F9** (**⌘+F9** on macOS) at its statement. The keyboard shortcut selects **Condition**. Press **Tab** for **Log {expr}** or **Shift+Tab** for **Every N hits**. Press **Enter** to finish and return to the script.

For example, enter `dt > 0`, set the interval to 60 and enter `dt={dt}`. On every sixtieth visit, the debugger tests the condition and prints the value in the Console if the condition holds. Leave the log field empty to stop instead. The list beside the file name lets you search by path, condition or status. After a reload, a moved statement must have a unique match inside its function.

In **scriptreload**, open `scripts/demo/reward.aes`. Choose **… → Choose Script Stop Filter**, type `Granted` and select the signal. Open `tests/scenarios/single-reward.scenario.json` and choose **Debug Scenario**. The script stops before delivering the signal. At this point `self.Coins` is already 12. Continue to finish the test. Choose **Clear stop filter** to remove the filter.

The same list includes function entry, event handlers and individual VM error codes. To limit a filter to one owner, select one node in the hierarchy and check **Only selected node** before choosing the row. With the row highlighted, Ctrl+Enter (⌘+Enter on macOS) also limits the filter to the selected node. Reopen the list after changing the selection. **Break on Script Error** still catches every error. Turn it off to catch only the chosen error code. A filter leaves line breakpoints and game pause settings unchanged.

To keep a private Play recording, pause at the end of the run and choose **… → Save Private Play Recording** in Code. Stop Play and choose **… → Open Play Recording**. Search by date or by the first characters of the file ID. Highlight a recording and press Enter. Game View replays from the latest scene entry, verifies the final state and pauses. Press Stop to cancel. Scrub across the scene markers to inspect earlier visits. Resume from an earlier frame to create a branch. Saving the branch keeps the original file.

While paused, choose **… → Go to Play Frame or Tick**. Leave the field empty to see each visit to a scene. Type `42` for frame 42 or `t42` for the first frame ending at tick 42 in each visit. A tick inside a frame with several simulation steps has no separate frame boundary. Use the arrow keys and Enter to jump. When you release the timeline, the recorded music loop follows the new position.

Pause at the end of a branch and choose **… → Compare with Play Recording**. The read-only comparison marks the saved recording with − and the current run with +. Jump to the first different input, scene entry, timing or external result. If one recording ends earlier, the jump stops at the last available frame. By default, the comparison checks state at the two endpoints. A temporary change can disappear before then.

While paused, choose **… → Inspect Play State**. The read-only tab shows the state hash, scene entry frame and number of frames to replay. The service list distinguishes state hashes from snapshot codecs. A service with a hash alone can participate in comparisons. A portable snapshot requires a compatible codec for every owner and a completed frame. Use `aego test --determinism --json` to see the registered codecs under `SnapshotOwners`.

At a breakpoint, **Inspect Play State** shows the last frame you can replay. The debugger shows the call in progress. Continue and pause at a frame boundary to read the new hash or save. A recording resumes from scene entry and replays the inputs. A portable world snapshot restores an intermediate state directly. For example, the two-process `TestPortablePulse` restores the 2D pose and script state on either side of a signal. Its scene has a fixed hierarchy and components. Physics and other services need their own codecs.

If a coroutine is waiting on an external timer, save a recording. Replaying from scene entry recreates the timer, active contacts and animation playback. A standalone VM snapshot rejects an external wait without a registered codec. Once the timer fires, a snapshot can preserve a wait such as `yield frames(2)` and two references to the same array. `TestImpactReplay` checks that the contact starts once and the animation marker fires once after the coroutine resumes.

To catch a change that lasts one tick, choose **… → Record Fixed Tick Hashes** before starting Play. Save a recording, rewind past the suspect frame, resume and compare the branch. Code shows the first differing tick, the scene visit, and the hashes for the affected services. Click **Go to frame** to inspect the end of that frame.

At 30 FPS a frame can contain two simulation ticks. The comparison stops at the first change in the recorded inputs or timing. The trace takes up to 16 MiB of the history budget. Reopen a recording to verify the ticks from the last scene entry. Services without a state hash remain unverified.

The project stores recordings in `.aego/recordings/`. Each file contains controls, progress, external results and scene transitions. Keep it private. The editor rejects typed text, local callbacks and changed project inputs. The recording needs the same imported assets, scripts and modules. It reconstructs the selected scene from its saved source and entry data. The limits are 36,000 frames, 256 scene entries and 32 MiB per recording.

When you step over a `yield`, the editor tracks that coroutine through its wait. The strip shows the remaining time, frame count or awaited coroutine. Click the strip to inspect the locals saved at `yield`. Click the function name to open that statement. **Cancel step** drops the pending stop and lets the coroutine keep running. If the owner disappears or the scene changes, the Console explains why the step ended.

**Pause** (F6) holds game time. **Step Fixed Tick** (F7) advances one tick while paused. When a script hits a breakpoint, the toolbar switches to **Continue** (F5), **Step Over** (F10), **Step Into** (Alt+F11) and **Step Out** (Shift+F11). Continue finishes the interrupted work. If you were stepping a paused game, the game stays paused.

Start Play. The code editor opens at the pending statement. Open the stack above the code or choose **… → Show Call Stack**. Type a function or file name. Use the arrow keys to select a caller and press Enter to inspect its variables. Home and End move to the first and last matches. Continuing closes the inspection for that stop.

Select `dt` in a stopped update handler and choose **… → Watch Expression**. You can also try `dt > 0` in the inline **Watch** box. The selection must be on one line of the running source and fit in 256 bytes. In **Window → Watch**, prefix a frame expression with `$`, for example `$dt`. Calls and assignments are disabled. A script stop holds the unfinished tick. Resume before rewinding.

| Action | Shortcut |
|---|---|
| Continue | F5 |
| Step over a call | F10 |
| Enter a script call | Alt+F11 |
| Return to the caller | Shift+F11 |
| Watch the selection or the variable under the caret | Ctrl+F8 (⌘+F8 on macOS) |
| Run to cursor | Ctrl+F10 (⌘+F10 on macOS) |

The stack row shows the file, line, column, reason, scene, tick and node path. Click the hierarchy icon next to the step buttons to select the owner of the current call. While stopped, **Console** and **Problems** show the selected call and its coroutine number. Click the row to return to the source position or the hierarchy icon to select its node. The row disappears on resume. Double-click a logpoint message in the Console to open its source position.

At a breakpoint, Code, Console, Problems and the status bar show the tick and game frame of the suspended instruction. A scenario has its own clock. Stepping through statements in one frame keeps these counters fixed. The replay timeline advances only after the frame completes.

F11 still controls full-screen Play. The Play toolbar advances game frames and fixed ticks. Script steps advance statements.

Run to Cursor requires an executable line in the loaded file. The target remains visible in Code across game frames. Click **Cancel step** to remove it and keep playing. Any other stop also clears this target. Your regular breakpoints stay in place. After editing, compare your buffer with the running source before trying again.

Saving compiles the script even with file watching off. If you save several revisions while stopped, the current call finishes on the loaded version. The next safe reload applies the latest successful build once. Check **Problems** for errors in later edits. **Stop** discards the unfinished call. Breakpoints stay in your local project preferences.

You can filter the call stack, switch to a caller and open the stack again in the other tab. The same search and scroll position are waiting there. Locals keep a separate filter for each call. Type to replace the selected search text. Continuing or stepping clears these temporary views.

At a breakpoint, point at a local variable, parameter or script field, or place the caret on its name and press **Ctrl+Q**. The tooltip shows the function and value from the selected stack frame. Choose another frame to inspect its values. Editing the running source hides the value until the text matches again.

Press **Ctrl+F8** on a variable to follow it in **Watch**. For example, placing the caret on `motionPhase` in the platformer pins `$self.motionPhase`. To watch a calculation instead, select `dt > 0` before pressing the shortcut.

Open **… → Inspect Local Variables** and type a name to filter the list. Press Tab or click the arrow to expand an array, struct or vector. For example, expand `points`, then `[0]`, and select `Y` to inspect `points[0].Y`. You can use the same path in a breakpoint condition or logpoint. Page Up and Page Down move through long lists.

Press Enter to put the selected expression in Watch. Click the Watch icon beside a valid result to keep the expression in the Watch panel. It starts with `$` there and follows the selected stack frame. After Continue, the value is unavailable until the next stop.

Use `self.Slash != nil` as a breakpoint condition to stop only when the player has a Slash reference. The Watch panel shows its node ID while the target is alive. For live node, component and script references in Play, click the hierarchy icon or press Shift+Enter to select the target node. Right-click a row or press Ctrl+Enter (⌘+Enter on macOS) to copy the displayed value. If the source has changed, click **Running older source** to compare the loaded text and your buffer.

To follow an asset while stopped, filter the locals by `self.Repairs` in **Last Signal**. Press Shift+Enter or click the references icon. The selected stack frame supplies the asset ID, even when the script has replaced its initial value. The list shows uses in your project. Its build details describe the last published output. A missing asset can still have references. After you edit the running source, use the locals list until the declaration matches the loaded code again.

Choose **Show Running Source** from the Code tools menu while stopped. The read-only tab opens at the selected call. Its header identifies the loaded file, line and source hash. Choose another frame and repeat to refresh the same tab. The original tab keeps your unsaved edits.

In **Last Signal**, open `scripts/radio/receiver.aes` and hover over `narrative.rate` in the call to `settings.GetInt`. Dialogue speed ranges from 0 to 240 characters per second. Zero reveals the whole line. Press F12 on the key to edit its default or F1 to read its reference. Hover again to compare an unapplied change with the active value. The tooltip lists platform overrides and the selected build preset when they supply a value.

Search Everywhere finds settings by English and Russian labels, current keys and former names. Press Enter on a settings diagnostic in Problems to go to the field. F1 opens its reference.

To see what ships with a script, export **Last Signal** and return to `scripts/radio/receiver.aes`. Point at the `Repairs` field name. The tooltip shows the package and stored size from the build report. For Web it also shows how much of that asset loads at startup. Choose **… → Show Asset in Build Report** to jump to the row. Click the row for references. If two instances use different dialogues, select the intended owner in the scene first. Export again after a change to refresh these figures.

To check a settings edit, change the window title in **Project Settings → Display**, then click the comparison icon beside **Revert**. Code marks removed lines with a minus and new lines with a plus. Return to settings to apply or revert. If the file changed on disk, reload before reviewing the change again.

### Find an expensive script call

During Play, click Record in the header of an open `.aes` file. Click again to see the call count and cumulative self time beside the code. Click a timing to inspect those calls in the Profiler. Measurements are attributed to function entries and calls into Go. Editing the text hides the labels until the file matches the recording again.

In Play, open **Profiler → Scripts**. The editor times consecutive updates of the same script type as a group, in execution order. Pauses at breakpoints are excluded. Choose **Script counters** for totals or **Record script calls** to capture up to 8,192 completed intervals. Choose **Stop recording and inspect** to freeze the list. Select the last frame and the number of frames to include. Filter by function, file, phase or owner such as `#7`.

**Call tree** shows nested calls. **Rank by self time** groups calls at the same source position. Self time excludes nested calls, including callbacks into Aego Script. Times measure elapsed milliseconds during execution.

Hover over a row or the timing beside the code to see debugger stops and coroutine waits separately. Both are excluded from execution time. A wait runs from yield to resume and can include time with the game paused. A dash means the recording lacks the start of a wait.

Click a row to open the matching script build. The arrow next to a nested call shows its callers, even when a source filter hides the parent. A reload or a jump to an earlier frame starts a separate range in the recording.

To measure a change, filter by owner, choose the frames and click **Pin range for comparison**. Run the same scenario again, then select the corresponding frames in the new recording. A keeps the original measurements. B follows your selection. Compare the build, frame numbers and call counts before interpreting the change in self time and time in Go. A warning flags incomplete recordings. **Export anonymous script trace** writes only the current selection as Chrome Trace with numbered labels in place of function names.

## Rewinding Play

![Play mode: the Game View with the timeline under it](shots/play.png)

While a game runs in the editor, every frame is recorded: its time step, time scale, pause and the input the game saw. The bar at the bottom of the Game View shows the recorded frames.

- Drag the bar to scrub through them. The Game View follows the handle while you drag.
- `Ctrl+Left` and `Ctrl+Right` move one frame back or forward.
- After a rewind the game waits paused at that frame. Play or Step starts a new timeline from there and forgets the frames after it.

Portal crossings leave a marker on the timeline. Hover over it to see both scene names. Click it to jump to the start of the destination, or scrub to the left of it to inspect the previous level. Resuming from an earlier frame discards later crossings.

The editor keeps copies of the game along the timeline, so rewinding is quick even in long sessions. When a module keeps state that cannot be copied, the bar says "keyframes off" with its name. Rewinding then restarts the game from the scene as it was when Play started, and dragging back moves the cursor and rewinds when you release.

While the editor holds the game paused, nothing runs and nothing is recorded. A pause the game makes itself, such as a pause menu, keeps running and recording. Saves the game makes during playback are not written to disk again.

During a seek, save checks, deletions and write tickets use the results observed during Play. A newer file in the same slot stays untouched. Resuming from the past starts a live branch and can issue new writes.

For a native system, call `ctx.World.External(key, live)` from the simulation thread to sample a ready result. The callback returns an `int64` and an error. Keep network waits off this thread. Use a stable operation ID in the key, omit private data and apply the returned value to the game **after** the call. The timeline records the key, tick, value and a failure flag. It skips the callback during a seek. It checks the order of calls, including several calls in one tick.

Keys are 1–192 bytes. Calls cannot nest. Exceeding 1,024 results per frame or the history budget ends recording. Code outside this API still needs its own replay guard. For irreversible transactions across live branches, use an idempotent receiver.

### What ends the recording

- An edit in the running scene ends the recording at the frame you are on. Earlier frames can still be rewound to. An edit made before the first frame becomes the new start.
- An asset or script reload, a tuned data asset or a changed setting drops the whole recording, because a replay would run with the new values.
- When the history reaches its memory limit, the oldest part is dropped and the bar starts later.
- A module that declares itself non-deterministic turns rewinding off, and the bar names it.

Selections, watches and the Event Monitor follow the rewound game. Node ids stay the same, and events from playback are hidden unless **Show replayed** is on in the Event Monitor.

## Event Monitor

**Window → Event Monitor** lists what happened in the running game: script signals, collisions and triggers, script faults, nodes created and destroyed, scene changes, audio and gameplay events such as damage, deaths and pickups.

- Every row carries the frame and the fixed step, the same numbers as the Profiler. Clicking a frame in the Profiler's strip filters the monitor to it.
- Click a row to select its node.
- Engine events are listed for nodes with a handler. With **Selected nodes** on, every event of the selected nodes is listed.
- **Export** writes the filtered rows to `.aego/user/events.log`.
- **Break on** pauses Play when an event of a listed kind matches the text after it, for example `OnTriggerEnter`. The pause lands on the fixed step of the event.

## Watch

**Window → Watch** shows live values such as `Player.PlayerController.Velocity`, `Enemy.EnemyAI.Speed` or `time.Tick`.

- A row is a node path from the scene root, then a component or script name, then a field. `.x .y .z .w` pick one part of a vector.
- `Ctrl+Alt+W` in the Inspector adds the field under the mouse.
- At a breakpoint in the platformer’s player script, add `$self.Slash`. Click the hierarchy icon to select the node. In **Last Signal**, stop in the receiver script and add `$self.Repairs`. Click the references icon to see where the current asset is used.
- You can also click the row and press Shift+Enter. Right-click to copy the value. Switching stack frames updates the value and resuming removes the link. Expressions starting with `$` also work when debugging a scenario.
- A row with a comparison, such as `Player.Health.Hits >= 3`, pauses Play on the fixed step it becomes true.
- **HUD** shows the rows over the Game View.

## Debug Draw

**Window → Debug Draw** lists the debug channels of the running game with their counts. Click a channel to hide or show it, or use a preset. Physics channels follow the Physics menu.

## Crash Reports

Open **Window → Crash Reports** and search by file, error code or engine version. Click a report to open its first script frame. Use **…** to choose another call. When the report includes a source hash, the editor checks the open text or the file on disk. It blocks the jump if the code has changed. Older reports only have a line number.

To keep a checkpoint before reproducing a fault, pause Play and choose **Save Private Play Recording** in Code. Resume and reproduce the fault. In **Crash Reports**, search for **Replay**, stop Play, then click **… → Replay to saved frame**. The editor checks the project and opens the last recording you saved on this branch. Execution pauses at its final frame. Rewinding past that frame and recording new input starts a branch without that checkpoint.

The link points to a local file in `.aego/recordings/`. The report holds only its identifier. If you move the file or change the project, restore the matching version before replaying.

Local reports in `.aego/crash` may contain names, messages, logs and scenes. Keep that directory private. Click the export icon to review the JSON, then click it again to save a ZIP in `.aego/diagnostics`. The summary replaces file names with numbers and contains no replay data. The editor never sends the archive.

A Go stack records calls. An operating system dump can also contain private memory. The PID belongs to the original process. The collector status describes the current computer and cannot confirm that a dump was saved. Use `aego crash provider` to check local support. Keep memory dumps outside the project.

Select a local attachment below the stack to read up to 128 KiB in a read-only Code tab. The trash icon asks for confirmation before removing the original report. Saved ZIPs remain available.

- `engine { crashScene=false }` excludes the play scene from the report.
- `engine { spikeMs=50 }` adds a *spike* report for frames slower than 50 ms.
- A worker failure saves a Go stack. Check `manifest.json` for omitted sections. New reports have a 16 MiB limit each, with up to 32 reports and 128 MiB in total.

Choose **Session metrics** in this panel for a local summary since the editor opened. A row such as `import` shows the number of operations and their mean time. The JSON export in `.aego/diagnostics` includes totals and maxima in microseconds, the interval in milliseconds and numeric versions. Pause stops collection. Clear erases the counters. Both stop sharing and discard unsent data.

The standard editor has no receiver. A host can set `edit.Config.MetricsReceiver` for the project. Only **Share metrics → Allow for this session** starts sending new counts and timings, once a minute. History, source text, file names and device identifiers stay out of the payload. **Stop sharing** cancels the current request. A failed interval is discarded. Remote examples cannot enable this receiver.

## Build presets

Choose **File → Export**. Set the target and profile, then open **…** next to **Preset**. Choose **Save preset** and enter a name such as `Web QA`. The project stores the preset with its own ID. **Duplicate preset** creates a separate copy. Use the same menu to undo or redo a preset edit.

- For Web, enable **Start muted** to leave audio off until the player enables it.
- For a desktop target, choose the host architecture, amd64 or arm64. The target still needs a matching toolchain and SDL build.
- Release stores prepared assets in a package. **Uncompressed pak** keeps the entries uncompressed for comparison.
- **Output limit** sets the maximum total file size in bytes, including web encodings. Zero disables this extra limit. The exporter measures the candidate before replacing a working build.

An asterisk marks a change to a saved preset. **Check** validates the project and output location without writing a build. Click **Export** to build. The preset list also remembers the last six successful configurations and their local output folders on this machine. Restoring a configuration leaves the project files alone. Rebuild to run it.

For a Release build with several scenes, select **Packages by level** in the preset menu. The game starts with the core package and opens additional packages on demand. Ship the manifest and its packages together. Keep the option off for players that only read a single archive.

To use the same settings from a terminal, run `aego export --preset "Web QA" --check` in the project folder. Remove `--check` to build. See [CLI](ref:cli) for report comparison.

---
id: editor/add-component
icon: ui.plus
parent: editor
order: 1
title: Add Component and Create
---
# Add Component and Create

One palette adds components and creates nodes. It finds an item from a few typed letters and shows what comes with it before you add it.

![The palette: "col" lists the colliders, the right pane describes the highlighted one](shots/add-palette.png)

- `Ctrl+Shift+A`, or **Add Component** in the Inspector, adds to the selected nodes.
- `Ctrl+Shift+N`, **Create…** in the Hierarchy or Scene View menus, or the **+** buttons create a node. **Create Empty** is `Alt+Shift+N`.

## Search

The search field takes the keys at once, so `Ctrl+Shift+A`, `mot`, `Enter` adds Motion 2D without the mouse. The query matches, in this order:

1. the start of the name: `mot` finds Motion 2D;
2. initials: `vc` finds Virtual Camera 2D, `cf2` finds Camera Follow 2D;
3. the start of any word: `fol`;
4. any part of the name: `box` finds Box Collider 2D, then Hitbox 2D and Hurtbox 2D.

Within each kind of match, items you add more often come first.

| Key | Does |
|---|---|
| ↑ ↓, PgUp PgDn, Home End | move the highlight |
| Enter | adds the highlighted item, the first one by default |
| Shift+Enter | adds it and keeps the palette open |
| Tab | switches the alternative of a requirement |
| Ctrl+D | stars or unstars the item |
| Esc | closes |

With an empty query the palette lists the eight items used last, your starred items, then the categories. Categories are folded, except those you used, and the palette remembers which are open.

## What comes with a component

The right pane shows the component's documentation and what comes with it:

- **Also adds** lists the components it requires. They are added first, in the same step.
- **Needs one of** appears when any of several components will do. The first is picked; `Tab` or a click picks another.
- **Also add…** check boxes offer components that usually go with it, such as a collider for Motion 2D. They start unchecked.
- Items that cannot be added are grey, with the reason: already on the node, needs a 2D node, one per scene, or two components that drive the same node.

With several nodes selected, the component goes on every node it fits, and the pane names the nodes it skips. Everything one pick adds is one Undo step. Project scripts are listed under Scripts with their package on the right.

---
id: editor/agent
search_names: [agent cannot see scene, agent scene access, unsaved scene]
icon: panel.agent
parent: editor
order: 2
title: The Agent panel
style_allow: [agent]
---
# The Agent panel

The Agent tab, next to the Inspector, talks to Claude Code about the open project. It answers questions, reads the scenes, the scripts and the documentation, and proposes changes that you apply.

The model uses the same tools as `aego` and [`aego mcp`](ref:agents), on the editor's open documents. It sees unsaved edits, and what it changes in an open scene or script becomes an Undo step there instead of a write to disk.

## Setting up

1. Install Claude Code, the `claude` command.
2. Sign in once by running `claude` in a terminal.

The panel looks for `claude` on your PATH. When it is not there, the panel says so and takes the path of the program; **Check Again** looks once more. Claude Code only gets the aego tools: no shell and no file access of its own.

## Asking

Type in the field at the bottom and press `Enter`. While the agent answers, **Send** turns into **Stop**, which ends the answer and rejects whatever still waits. Under the field the panel shows what the last answer cost and how long it took.

- Type `@` to pick a node of the open scene or an asset. It goes in as a chip; the agent gets the node's id and scene, or the asset's path.
- Right-click a node in the Hierarchy and pick **Ask Agent…**, or a problem in Problems and pick **Ask Agent to Fix**. The text waits in the field until you send it.
- With an empty transcript, the panel offers three examples; a click sends one.

## Steps

Each tool call is a row: an icon, what the agent did and what it found, such as **Read scene main.aescene · 48 nodes**. Steps that only read fold into one row, **Looked around · 9 steps**; open it to see each step, and open a step to see its result laid out: search results, a node tree, fields with their values, assets, components by category, a log. A click on a result goes to it: a page of the documentation, a node, an asset.

While the agent works, the last row says what it is doing, **Reading the project…** or **Preparing a change…**. A step that failed shows its error with **Retry** and **Ask Agent to Fix**.

## Questions

When there is more than one way to do something, the agent asks with a card of options, the one it recommends first. Click an option or press its number. Type an answer of your own in **Something else…** and press **Answer**; when the agent lets you pick several options, tick them first. The agent waits for the answer and goes on with it.

## Changes

Every change the agent wants becomes a card, grouped by node: new nodes and components, and each field with its value before and after, by the names the Inspector uses.

- **Apply** makes the change, on the scene as it is now. **Skip** tells the agent no. **Dry-run** shows everything the dry run reported, with its notes and problems. A card nobody answers is skipped after ten minutes.
- With **Auto-apply** on, cards apply at once, except removals, moves, deletes and reference fixes. Those always wait for you and carry a warning sign.
- When several cards wait, **Apply All** above the first one applies them and the rest of that answer's cards the same way. It stops when the answer ends.
- An applied card folds to one line with a check mark; open it for **Undo** and **Select**, which selects the nodes it changed.

The agent is asked to send the edits of one scene together, so a new node with its components and fields is one card.

## Following the agent

The eye button in the header, **Window → Follow the Agent** or `Ctrl+Alt+F` turns following on. While it is on, the editor shows each step where it happens:

![Following the agent: its marker on Player in the Hierarchy and the Scene View, its own selection outline, and the Inspector at Motion 2D](shots/agent-follow.png)

- A scene step opens the scene, selects the node with an outline of its own in the agent's colour, frames it in the Scene View and shows it in the Inspector at the component. Your own selection stays as it was, and **Delete** and **Copy** still act on it.
- A changed field lights up for two seconds, a new node or component lights whole, and a removed node fades where it was.
- A script step opens the script at its line. The lines a waiting card would change show their new text as ghost lines; once applied, they stay marked in the gutter for a while.
- A run or a check brings Problems or the Console forward, with the new entries lit.

The agent's avatar marks where it works: on the node in the Hierarchy, over it in the Scene View, on the component in the Inspector and on the lines in the code editor. The row under the header says where it is; a click goes there.

Any click, key or scroll of yours outside the Agent panel pauses following, so the editor never moves under your hands. **Resume Following** goes on at once; after 30 seconds without input it goes on by itself.

When you edit a field the agent is about to change, the Inspector says so, and your change is made again after the agent's, as its own Undo step.

The dots above the message field are the steps of the session, coloured by what they did. Point at one for what it changed, click it to go there, and right-click a change for **Undo to Here**.

## Scripts

The agent reads scripts and changes them with cards too. An open script changes in its buffer, as one Undo step of the code editor, and is saved like your own edits; a closed one changes on disk. A new script is a card as well, and **Undo** on it removes the file.

## Undo

Each applied change is one Undo step of the scene you edit, named `Agent: …`. A change to a project setting, such as gravity, is a step too, and Undo puts the old setting back.

- **Undo** on a card works while its step is still the last one. After other edits, use **Edit → Undo** or the Undo History.
- Changes made during Play go to the running game, like your own edits in Play: the agent's changes show in **Play changes** when you stop, where you keep or drop them.

## Sessions

The header shows the session by its first message, and what the agent does: idle, thinking, working or waiting for you. The menu next to **Auto-apply** has **New Session**, **History…**, **Plan Only** and **Stop**.

- **Plan Only** keeps the agent from changing anything: it describes the changes and their order, and you turn the plan into changes when you turn it off.
- Each conversation is written to `.aego/user/agent/<date-time>.jsonl`, one line per message, tool call, result and card state. **History…**, or a click on the session name, opens an earlier session read-only. A new message always goes to the current session.

## Context

The gauge in the header shows how much of the model's context window the session uses; it turns yellow past 80 % and near the point where the agent compacts its history. A click opens the layout:

![The Context popup: the window as one bar, the parts of the session with their tokens, the Scene part open with Drop and Pin](shots/agent-context.png)

- The total is what the model read for its last answer, as the CLI reports it. The parts are the editor's estimate of what it put there, scaled to that total: **Messages** (yours and the agent's), **Scene** (scene trees and nodes), **Code** (scripts the agent read), **Docs**, **Project & schema**, **Tool results** (runs, checks, changes), the editor's **Instructions** and **Tool definitions**, and the CLI's own **System prompt**. **Compaction buffer** is the room the CLI keeps; the history is compacted when the context reaches it, and the transcript says so.
- A part opens to its contributions, largest first. **Drop** leaves one out: the next message starts the session again with a shortened history, where your messages and the agent's answers stay, results become one-line summaries and dropped ones are gone. **Pin** keeps a result in full in that history.
- **Send with every message** adds the open scene and the selection to each message, so the agent knows what you look at.
- **Read limits** keep large reads small: a scene tree up to a number of nodes and levels, with the rest counted, a documentation search up to a number of results, and a script longer than the limit read in parts. They are kept in `prefs.aetext`.
- **New Session with Summary** asks the agent for a summary of the session, starts a new one and sends the summary, with the names of the nodes the session changed, with your next message.

## Game screens

Use **Create → Game screen (.aeui)** and drag the asset into a scene. The [screen workspace](ref:game-screens) previews edits before saving. During Play, open **Profiler → Game UI** to see layout passes, viewport changes, binding updates and the most recent owner. For a broken document, open the Console entry and use its agent action to share the asset ID and revision.
