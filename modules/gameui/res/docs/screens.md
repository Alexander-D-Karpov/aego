---
id: game-screens
title: Game screens and button actions
icon: file.screen
group: gameplay
order: 46
---

# Game screens and button actions

Open **examples/ui-coop** and play the main scene. Click **Right** to move the marker. Press Left and Enter to move it back. The outline shows which button receives Enter. The scene listens for one action when you release the pointer over the same button. Drag away before release to cancel.

## Change a button

1. Open **assets/console.aeui** in Assets. Click the left button on the canvas.
2. Under **Binding**, remove the translation binding for this button. Change **Text** to **East** and **Action** to **right**. The label is for the player. The action is the string sent to the script.
3. Start Play and press Enter once. The left button now moves the marker to the right. Stop and undo three times to restore the text, action and binding.
4. Save the document and reopen it. Its IDs remain stable when you rename a button. The current focus and pressed state belong to Play.

In a new project, use **Create → Game screen (.aeui)** and choose a path under assets. Drag the file onto a 2D scene to add a node with a UI Root. You can also add the component to an existing node and choose the document in the Inspector. Attach a script to that node and handle `OnUIAction(action string, player int)`. The Console script uses OnUICommand for the extended payload. Use the action name **start** for the starter button. Scene commands reach the script on a fixed tick.

Select **Right** in `assets/console.aeui`. In **Properties**, **Script event** is set to `OnUICommand`. Try **Interact** to see the action and callback in the status bar. In **Play**, open the UI inspector and click the button to check the same pair. For a button that only needs the name and player, choose `OnUIAction` and implement that function on the owner.

## Choose the input owner

Use **Player** −1 for a shared screen, or 0 through 3 for a particular player. **Order** controls stacking. Higher values draw last and get the first opportunity to handle the pointer. **Visible** controls the initial state. Call `Open()` or `Close()` on the UI Root to change it from a script. **Scale** multiplies the fitted size and accepts 0.25 through 4.

In the UI Root reference experiment, press H to close the controls and S to reopen them. Select the reverse document to exchange the button directions. Reset restores the original setup.

## Files and export

A version 1 screen stores logical dimensions, a root ID and an ordered tree. A panel lists its children by ID. A label displays text. A button has text and an action. An include references another screen asset. Use distinct IDs for each placement, even for two instances of the same file. A rectangle uses x, y, width and height relative to its parent. A missing rectangle fills the parent.

Keep the .meta beside the source. The importer follows asset dependencies and prepares a binary document for the runtime package. The source limit is 2 MiB and 4,096 elements per file. A screen can expand to 16,384 elements, 64 levels, 128 documents and 16 MiB of prepared document data. If an import fails, fix the asset or element identified by GUI001 before exporting.

## Fit one HUD to several screens

In Signal Station, resize the window from landscape to portrait. The two buttons share a center anchor. Their inner edges remain eight logical units from the center. The left button uses a right pivot. The amber greeting uses Noto Sans Arabic supplied with the example. Its diacritics are separate glyphs.

For a screen of design size W × H, let x and y be the output width divided by W and the output height divided by H in final pixels. Choose a scaleMode in the document.

| Mode | Pixels per logical unit before UI Root Scale |
|---|---|
| fit | min(x, y). A 1280 × 720 screen at 1920 × 1080 uses 1.5. |
| match | x^(1−t) × y^t. Set matchHeight t from 0 to 1. |
| constant | Backing pixels per window unit. |

Set responsive=true to fill the output in logical units. Otherwise the design rectangle is centered. Screen coordinates start at the upper left. The renderer rounds absolute edges to the nearest pixel with ties away from zero. The right and bottom edges belong to the next rectangle. The final surface already includes pixel density. Changing the resolution of the world pass leaves these coordinates alone.

The safe area is intersected separately with each output. Use fullBleed=true on the root panel for a background extending to the edges and leave its controls inside the safe area. On a native host, SetOutput accepts a player index and normalized rectangle. SetReadability accepts a text multiplier from 0.5 to 4 and extra padding in logical units. SetHighContrast enables the high contrast palette.

## Arrange elements

Use the following fields in an .aeui document. The controls in the example show the syntax.

| Fields | Meaning |
|---|---|
| anchors, pivot, offsets | Minimum x/y and maximum x/y anchors in [0,1], local pivot x/y, and signed left/top/right/bottom offsets. Equal anchors pin an edge or center. Distinct anchors stretch it. |
| width, height | fixed uses preferred or rect. auto measures content. fill takes remaining space. percent takes the matching fraction in the percent pair. |
| min, preferred, max, weight, shrink | Horizontal and vertical pairs. A zero maximum is unlimited. After a bound is reached the remaining space is shared again. |
| flow | free for absolute children, overlay for aligned layers, row, column, grid or scroll. A row owns x and width, a column owns y and height. |
| padding, margin, gap | Four sides in left/top/right/bottom order inside a container or outside a child, and spacing between siblings. |
| align, justify, aspect | Cross-axis alignment and main-axis distribution use start, center or end. Use stretch on the cross axis. Aspect is width divided by height. |
| columns, minColumn, columnBelow, hideBelow | Fixed count or automatic columns from minimum width. Switch a row to a column or hide decoration below a canvas width. |
| overflow | clip by default, shrink for constrained rows and columns, wrap for rows or scroll for a scrollable container. Wheel input goes to the innermost scrollable panel that can move. |

Natural widths precede width allocation. Heights use the allocated widths. With an auto parent and a percent child, the first pass uses the child's intrinsic size. Then it resolves the fraction once. Clips are rectangular intersections with all ancestors, including for pointer input.

## Share a style

The styles list in console.aeui sets the appearance of both buttons. Select one button in Assets and use **Fill** to try a local color. The source line underneath shows where the color came from. **Reset override** drops only the local property. Undo restores it. In Try, select reverse to compare a second palette.

Use theme to reference another screen's styles. Each rule has a kind and optionally a variant and state. Base values, inherited theme, document theme and variant are applied in order. States follow in selected, hover, pressed, disabled and focus order, then local overrides. Disabled suppresses hover, press and focus. High contrast is last. Use fill, ink, border, borderWidth, focusColor, tint, sprite, font, fontSize, leading, inset, cursor and duration. Durations use seconds. Use arrow, hand, text or crosshair cursors. State changes cannot change font metrics or insets.

For a progress bar, **Fill** colors the part that represents the current value. Set **Focus ring** to match the marks on sliders and checkboxes, the selection in a list or tab strip, and the scrollbar. High contrast takes precedence.

For images choose native, contain, cover, stretch or nine in imageMode. Supply slice as four whole source pixels in left/top/right/bottom order. A small destination shrinks opposite borders proportionally. Set flipX or flipY to mirror the source. Use pixelArt for nearest filtering. Atlas crops use the original untrimmed bounds. This profile uses axis-aligned atlas regions.

## Supply a font

Place a single-face TTF or OTF beside a matching notice such as NotoSansArabic-Regular.ttf.license.txt. Keep the generated .meta with the font. Reference the font asset in a label and set language, rtl and wrapText where needed. The importer retains substitutions and outlines in AEFN so the game needs no system font. An outline face can be up to 24 MiB. A world can cache 32 faces totaling up to 64 MiB and four 1024 × 1024 glyph pages. The default UI font is a baked bitmap. The example uses an unmodified [Noto Sans Arabic](https://github.com/notofonts/arabic) under the [SIL Open Font License](https://openfontlicense.org/).

## Operate the station

Open **Station settings**. Pick a frequency with the D-pad and A. B cancels the list. A tap outside closes the list and leaves **Boost** unchanged. Adjust **Power** with Left and Right, or drag its thumb. Enter a **Call sign** and press Enter. A blank name keeps the field open. Press Escape to discard it.

Select **Cell** and **Socket** in turn, or drag between them. The power cell moves once. **Aerial** takes a wire, so dropping the cell there leaves it in place. Use **Back** to return to the button that opened the dialog. Try these actions with one finger on the canvas.

## Choose a control

Each element has an ID within its document. An include gives each placement a distinct identity. Set accessibleName when the visible name is insufficient. Use decorative for a purely visual element. A disabled button keeps its place. hidden=true reserves a blank space. visible=false collapses it. hit=pass lets lower elements receive the pointer, and hit=block stops the pointer.

| Kind | Configure and try |
|---|---|
| panel, scroll, spacer, separator | Group children in a panel. A scroll container clips its children and reveals the focus target. Drag at least six logical units to scroll by touch. A spacer reserves space. |
| label, image, hint | Use textAlign=start, center or end. Set maxLines to limit wrapped labels with a cluster-safe ellipsis. A hint reads the current binding for its action. |
| button | Assign action. Press and release inside to send it once. Set repeat=true for a repeating control. |
| checkbox, toggle, radio | Set checked for an initial check mark. Give radio buttons one group and distinct keys. Selecting one clears the others. |
| slider, stepper, progress | Use range=[0,100], step=5 and value=50. Set direction to right, left, up or down. Home and End reach the exact limits. Progress is read-only and uses an empty bar for equal limits. |
| textInput | Set placeholder, maxLength and validator to none, required or integer. In multiline mode Enter adds a line and Ctrl+Enter commits. Use Shift with arrows to extend the selection. |
| dropdown, list, tabs | Give each entry in options a stable id and a label. Use key for the initial selection and rowHeight for list rows. A tab can name a panel. Left and Right change tabs. Page Up and Page Down move through a list. |
| dialog, popup, notice | Set a button's target to the element ID. Add close=true to a return button. A popup follows the invoking button. A notice stays for at least one second. |
| slot | Use item for the object key, itemType for its type, and accept for the destination type. Escape cancels a pending transfer. |

Set initialFocus on the first useful control. Tab and Shift+Tab follow tabOrder and then document order. Use noWrap to stop at the ends. For arrows, focusLeft, focusRight, focusUp and focusDown override the geometric search. The stick engages at 0.56 and releases at 0.32. The first repeat takes 0.38 seconds and further repeats take 0.09 seconds. A tooltip uses tooltipDelay in seconds and tooltipGap in logical units.

Input actions named UISubmit, UICancel, UINext, UIPrevious, UILeft, UIRight, UIUp and UIDown override the defaults. A dialog covers its player's controls. A shared dialog takes priority over local dialogs. Release the confirmation button before using it again for a gameplay action.

## Bind a value and confirm an edit

Play the station. **Right** damages the hull, **Left** repairs it. Inspect Hull and Hull readout in the screen asset. Both read gameplay.Health.current on Console. The progress bar also reads gameplay.Health.max. Change Max on the component before Play to rescale the bar. In [aego/ui](ref:aego/ui), Attach changes the model for one instance. The document keeps working when another scene uses the same screen.

Inside an element, add a bindings list such as `bindings=[{source=script path="Console.Power" target=value mode=commit}]`. Use a separate entry for each target. A missing optional value can show a fallback, for instance `optional=true fallback="Waiting"`. Inspect Issue in the element readout for missing required values and invalid types.

| Field | Choices |
| --- | --- |
| source and path | param reads a named screen parameter, component a Type.field path, script an exported Script.Field, setting a settings ID, action the held state of an input action and locale a string key. |
| target | text, checked, value, min, max, selection, payload, enabled or visible. A selection uses a stable key. |
| mode | read follows changes. once keeps the first resolved value. commit writes a confirmed edit. Each control can have one write target. |
| transform | positive tests a number against zero, invert flips a boolean, normalize scales a read-only value into the unit interval using its bounds. |
| format and round | Use a text format such as "Hull {value}". For a numeric edit targeting an integer choose nearest, floor, ceil or truncate. |

Use `bindings=[{source=param path="reply" target=payload}]` on a button to send a string in the key argument of OnUICommand. In `examples/last-signal` the key combines a prompt token and a reply ID. Changing the payload while a pointer is held cancels the press. Check the key against the current offer before accepting a queued command. Replay also checks the recorded key. The payload is read-only and limited to 65,536 bytes.

**Station settings** opens a dialog. Set Power and enter a call sign. Press Enter to commit or Escape to cancel the text edit. An external change leaves your draft on screen. If you confirm a stale draft the game preserves the newer model value and reports a conflict. Model refreshes never send gameplay actions.

## Pause and replay

Press P or Start for cargo. The list is populated by key from Console.Ready. Select Fuse, then Panel. Resume to finish the transfer once. While paused move Music, which edits a draft of audio.bus.music.volume. Apply saves the change to the settings store. Resume or Escape discards outstanding changes. In a custom dialog use settingsAction=apply and settingsAction=cancel on the buttons. F10 can open a second menu without releasing the first pause.

Use menu=true for a dialog bound to UIMenu. Set pause=true for a world pause and duration in seconds for an opening and closing transition. Game-time motion stops with the game. Use the default unscaled clock for the pause dialog. Changing direction starts at the displayed position. Reduced motion makes the change immediate.

Component and script writes take effect on a fixed tick. Version 3 input recordings contain accepted commands and their payloads. Replay skips the original gesture. Versions 1 and 2 remain readable. Recordings can contain submitted text, so use test data when sharing them. Rewind restores the pending transfer and the selection. A user's saved preferences stay current.

For Go, open **examples/native-rotator**. Move the speed slider across zero. The direction comes from sdk.GameUIOf and SetText, and the rotation reads the same Speed field as the slider. Listen accepts a node, placement ID, event kind, phase and handler. Keep the returned unsubscribe function. Use UIApplied for game effects and UICommitted for local presentation.

## Design a screen

Choose **Game UI** in Workspaces. Create a screen from Assets and choose an empty canvas, a start button, a health display, a pause menu, volume controls or a confirmation dialog. The health display watches the Health component on its model. Until it finds one, the bar uses the sample value 75. Place the screen on a node with Health to see its actual value. Dragging a screen onto a scene creates a separate node with UI Root and leaves the project input mappings alone.

- Click a row to insert a control or drag it onto the canvas. Select a panel first to make it the parent. Double-click an included row to open its source. Locking a row protects it while arranging the screen in this tab.
- Shift-click to select a group. Alt-click to cycle through overlapping items. Drag a corner to resize or drag the pivot to move it. Use the arrow keys for one logical unit, Shift for ten, and Escape to cancel. The wheel zooms at the pointer. Hold the middle mouse button to pan.
- In **Layout**, choose a parent, pin an edge or stretch between two edges. This recalculates the offsets to preserve the visible rectangle. Align a group along X or Y. The last button distributes the gaps. In a row, column or grid, drag to the insertion marker. The container calculates positions. Changing the layout keeps the free offsets for later.
- In **Style**, choose a theme document, state and color. Editing a theme rule affects every control of that kind with the matching variant in this sheet. A local override takes precedence. Select an image and choose **nine** to edit the four source borders in pixels.
- In **Binding**, select the target, source and update mode. Choose a compatible field or enter the model path. Try a sample value before applying the binding. An integer destination needs a rounding mode. In **Navigation**, choose a direction and click a neighbor. Clear the link to use the computed target.

In narrow tabs switch between Canvas, Tree and Properties from the toolbar. **Preview** changes the device size, orientation, safe area, split width, density, text scale, contrast, controller and player. **Interact** runs a disposable instance. Its buttons and sliders use private data. Switch back to Edit to discard its focus, menu and control state. Use Play to test the actual model. Save As creates a new resource and keeps the original tab's edits. Before exporting, save the listed screens or explicitly choose their saved versions.

## Inspect a running game

Release game input and choose **UI** on the Game View toolbar. Pick an element. The hit list includes covered and clipped elements. Choose a row to compare its authored rectangle with its layout, inspect bindings and follow **Open source element**. Switch sides with the arrow button when the inspector covers the target. Use the triangle button to record an interaction and release game input again. The Events tab keeps the last 128 receipts, including which placement received the event and the fixed tick of each command. Closing inspection clears the trace.

Run `aego test examples/ui-coop -run station` from the repository. The same fixture runs through `aego scene run --project examples/ui-coop --ui station --frames 120 --json`. The driver resolves stable screen, element and placement IDs. Give an included control its chain of include IDs and a repeated row its item key. Call scrollTo for an offscreen row. A click goes through hit testing and separate press and release frames. A blocked or ambiguous target fails with a diagnostic. See **tests/ui/station.ui.json** in the project for a complete example.

In a UI test, `{"do":"locale","want":"en"}` sets the starting language. You can then click the game's language button and check the translated labels. To keep a language fixed throughout the test, use `{"do":"setting","name":"settings.language","want":"en"}`. These tests leave the player's profile untouched.

## Translate a running game

Click the **EN** badge in Signal Station. The labels, badge and next announcement switch to Russian. Click twice more for Arabic and English. Open the station menu and type a call sign. Changing language leaves that text and the selected control intact.

1. In Assets, choose **Game translations**. Each project uses one `.aeloc` table. Choose a source language when creating it. In the example, open **assets/station.aeloc**.
2. Choose a language column or add a tag such as `pt-BR`. **Fill drafts** copies source text for missing rows in the current filter. Edit a translation, then press Enter. Approve reviewed drafts before shipping. Use **Leave intentionally blank** to distinguish a blank label from a missing translation.
3. On a screen, select a label. In **Binding** choose **locale** for the source and **text** for the target. Pick a key and apply. The document’s domain lets you write `left` for `station.left`. A context disambiguates keys, for example `menu.open@verb`.
4. In **Preview**, choose the language, +30% or +100% expansion and text direction. Compare the result with Play. Search by message, key or context. **Find uses** opens a screen or script from its reference. Declare dynamic prefixes under `Dynamic` in the table. An unused result only describes known references. Renames keep the entry ID and an alias for older clients. Undo reverts the rename.
5. Save the table. Play uses the working copy. Export checks the saved catalog, fonts, images and sounds. Resolve any external edit conflict before saving.

Use `ui.SetLanguage("ru")` for the current world. The setting `settings.language` stores a tag or `auto`. Old choices 0, 1 and 2 map to auto, en and ru. The editor language stays independent. Auto tries platform preferences in order. Each lookup tries the exact tag, ordered explicit fallbacks, compatible parent tags and finally the project source. An explicit script is preserved. Unsupported selections remain in the profile so they can work again after a content update.

### Counts and parameters

With the `aego/ui` import, `ui.CountText("station.items", "n", 21)` selects the form for the translation actually found. English yields **21 items**. `ui.DecimalText("station.items", "n", "1.0")` preserves one displayed decimal place. In Russian it produces **1,0 предмета**. Select a form from the count menu. Mark the count parameter optional in the source schema to omit its placeholder in a form. Escape literal braces with `{{` and `}}`. Use `ui.NamedText` for user text and `ui.FormatText` for multiple arguments. Each name maps to an object like `{"Type":"int64","Text":"9007199254740993"}`. Other types are `string`, finite decimal `number` and `formatted` for preformatted strings. Values are inserted literally.

A language may specify ordered `Fonts` by ID. In `Media`, a `texture` or `voice` has a `Base` asset ID and a `Variants` object keyed by tag. A running voice keeps its clip. A missing optional voice falls back to the next variant or remains silent. Labels resolve independently. Mandatory assets must exist. Use `ui.LocalizedAsset` for an explicit lookup.

### Exchange files

Choose CSV, JSON or PO. **Export copy** writes a new project-relative file. **Preview import** compares translations before one undoable apply. Use the full JSON format for typed entries. CSV includes key, domain, context, locale, form, text, note, state, ID, parameter schema, count name, source and translation revisions and aliases. Keep the header and IDs. UTF-8 BOM and multiline quoted fields are accepted.

PO exchanges one language with existing keys. Preserve `msgctxt` (qualified key), source singular and plural, and the AEGO comment containing revision data and categories without an integer index. The supplied integer formulas map to one/other for en, de, es, it, nl, sv and fi, one/few/many for ru and uk, zero/one/two/few/many/other for ar and other for ja, zh and ko. Unknown formulas stop import. Fuzzy translations require review.

## Set up a multilingual field

1. Import the individual TTF or OTF faces in Assets. Include each license beside its source with the suffix .license.txt. Use **Font family (.aefamily)** to choose the first face.
2. Set size, extra line spacing and weight. Add fallback faces for the scripts you need. Matching italic style takes priority, followed by nearest weight and then list order. A blank range allows every mapped character. Use hexadecimal ranges such as `0041-005A, 0061-007A` to restrict a face.
3. Enter a sample. Select each face to inspect the actual glyph count, units per em, ascender, descender and gap. The preview counts active atlas pages and estimates storage for the prepared fonts and RGBA pages. Put characters required for player names in **Required input characters**. Check the missing count before export.
4. Assign the family as the screen font or add its ID to the language's Fonts array in the catalog. Explicit widget sizes and line spacing override the profile. Keep the baked font for simple labels. The export checks required characters and message forms against the selected fonts.
5. In Signal Station, open Station settings, click the call sign and type `東京駅`, `你好世界`, `한국어` or `سَلَام (A12)`. The example includes a small selection of CJK glyphs. Supply your own fonts for a wider vocabulary. Unsupported input displays a replacement for the whole grapheme. The original string remains editable.

Left and Right move across visual caret stops. Up and Down choose the nearest position on another line. Home and End use the visual edges of the line. Double-click selects a word. Shift extends the logical selection. Copy returns that logical substring. Backspace and Delete remove whole graphemes, including combining accents and joined emoji. The maxLength setting counts extended grapheme clusters. A draft is limited to 64 KiB in UTF-8. A paste is one edit. Use Ctrl+Z to undo and Ctrl+Shift+Z to redo, or Command on macOS. Each history direction keeps up to 64 entries and 256 KiB of text.

An IME preview is underlined. Enter confirms the composition first. Escape cancels the composition first. Click outside to discard the draft. In a multiline field Enter inserts a line break and Ctrl+Enter submits. The browser uses one temporary textarea while typing. Leaving the field removes its input session.

An RTL locale mirrors automatic rows, columns and grids, including horizontal focus links. Absolute placements stay fixed. Turn on **Mirror icon in RTL** for a directional arrow. Leave it off for logos and physical button labels. Tabs in shaped text use four spaces. The Signal Station outlines are derived from [Noto Sans](https://github.com/notofonts/latin-greek-cyrillic) and [Noto Sans CJK JP](https://github.com/notofonts/noto-cjk) with the script in tools/genfont/station.py. The project and exports include their notices.

## Remap a control

1. Add a game screen with **Player settings** or **Remap controls**. Assign it to UI Root or include it in a larger document. Keep the dialog action `pref.settings` or `pref.controls` and the child actions when editing the layout.
2. In examples/ui-coop press F10. The settings module pauses simulation until the dialog closes. Existing games without a mounted template keep the built-in panel. A button with action `pref.open` opens the template on its own screen. This uses the pause policy of the dialog.
3. Search for Jump and press Enter. You can search by name, ID or translated help. Review the current source, effective value, default, availability and restart hint. Use Tab to move between fields and arrows to select a slot.
4. Choose a single control, chord or directions. Start recording, release the opening button and enter each part separately. Escape or Back on the assigned pad cancels. Disconnecting or waiting 15 seconds discards the candidate.
5. If a binding overlaps, cancel, replace the conflicting slot or swap compatible slots. The menu keeps a way back. Choose **Apply** and reopen the game. A seat keeps its binding when the pad index changes.

Revert reloads the current profile. Reset one field, a category or all fields by confirming the reset and applying it. If another screen has saved first, revert before editing again. Correct invalid fields before applying. Storage errors leave the draft open. On desktop, keep a supported display change within 15 seconds or the old mode returns. Browser games cannot change monitors. Project Settings edits the project layer through editor history. The running game writes the profile only.

## Show captions without sound

In Signal Station, mute the audio. Enable sound captions and leave speech subtitles off. Press P, move the fuse from Rack to Panel and resume to see the latch cue. Enable subtitles and change the language to hear or read the station identification. Both cues come from gameplay, including when Web Audio is blocked.

Set subtitle size, alignment, line count, speaker name, ink, background and opacity in the profile. Increase text size separately from UI scale. Use high contrast for a stronger outline. Reduce flashing keeps button highlights steady. Reduced motion limits panel and press animation. Screen shake has its own strength.

The semantic view reports visible roles, labels, states, actions and bounds in reading order for a player. A modal hides the background. A speech provider can announce focus, confirmations and notices. Private text stays out of announcements. Without a provider the game still accepts input.

## Give each player a pack

Use one UI Root per actor. Set Player to its seat index and reuse the same document across the roots. Use Player −1 for a single shared message or pause screen. The owner manages global dialogs and display, language and master volume. Players can change their own bindings and notification volume. Losing the owner's controller closes the affected dialog and releases its pause. A tap on a shared button goes to the session owner even if the button lies over a disconnected player's reserved area. Personal buttons only accept touches in their player's area.

Open `examples/ui-coop` and choose **Keyboard + pad**. Join with Enter and Start, then press Space and A. Move with A/D and the left stick. Put both pilots on their color switches. Press P or Start to open a personal pack, move the fuse and try a binding. The other pilot can keep moving. Cancel the exit prompt or confirm Leave. Replay the same route with `aego scene run --project examples/ui-coop --ui relay --frames 200 --json`.

### Restore a pack

Persist the inventory on the actor. When reopening the screen after loading or reconnecting, call `ui.SetSlot(ui.Find(screen, "Panel"), "Fuse", "fuse")` for the occupied slot and pass two empty strings for each vacated slot. The function rejects incompatible items and refreshes the display without emitting a transfer or playing a sound. Use the same `SetSlot` method on `sdk.GameUIOf(ctx)` in Go.

### Two players on a keyboard

In the [UI Root example](ref:gameui.UIRoot), focus the game and press C. Release each key before the next step.

1. Press Enter, then Space. The first receiver reads **P1 Ready**.
2. Press J, then K. The second receiver reads **P2 Ready**. This is an emulated gamepad. Use I and M to move its focus, K to toggle a switch. Use the arrow keys and Enter for the first receiver.
3. Press V to move the cameras side by side. Each player keeps a separate focus. Both hear the same music stream.
4. Press U. The second receiver keeps its switches while offline. Press J to select the reserved seat, J again to reclaim it and K to confirm. Reset returns to the station.

The downloaded project uses two players and starts in title mode. Calling `input.StartLobby("practice")` maps the last gamepad slot on a private input frame. A physical controller in that slot always takes precedence. Use mixed or pads in the game you ship.

## A menu in a new game

1. Run `aego new radio --template 2d` and `aego edit radio`. In **Create → Game screen (.aeui)** choose **Pause menu**. Save it as `assets/pause.aeui`. Drag it into the scene and save the scene.
2. Press Play and choose **Pause**. The dialog focuses **Resume**. Confirm with Enter. For a hardware shortcut add a button action named `UIMenu` to the active input context and bind it to Escape or Start.
3. Create a **Health display**. Add UI Root to the player with [Health](ref:gameplay.Health) and assign the new document. The two bindings read Current and Max from the player. In **examples/platformer-stable**, take a hit and check the bar, then use `F5` and `F9` to restore health and the localized count.
4. Use **examples/ui-coop/assets/station.aeloc** as a reference. In a language table add a message with domain `menu`, name `resume`, English **Resume** and Russian **Продолжить**. On the Resume button bind text to the locale path `menu.resume`. Preview both languages and check the narrowest screen with expansion at 100%.
5. Save all three assets and the scene. Run `aego check radio`, then `aego export radio --target web --release --out radio-web`. Serve that directory over HTTP and try Pause again. For a desktop build use `--target host` and a different output directory.

## A check without a window

From the repository root run `aego scene run --project examples/ui-coop --ui relay --frames 200 --json`. Compare the final door and slot state with the assertions in `tests/ui/relay.ui.json`. For a single layout use `aego ui layout assets/console.aeui --project examples/ui-coop --profile '{"width":960,"height":540,"catalog":"assets/station.aeloc","language":"ru","expansion":30}' --json`. Inspect Issues for text measurements and Elements for focus neighbors. Follow the [editing instructions](ref:agents) to apply changes.

## Measure a screen

In Play, open **Profiler → Game UI**. Compare measures, text runs and binding updates before and after changing HP. A fixed-width bar can change its fill without laying out the screen again. Scroll the pack and compare visible rows with retained capacity. Font data and glyph textures are shared by the outputs of this world.

Enable **Measure cumulative CPU time** to start a measurement. Switch it off and on to start again. Commands and renderer submission are reported separately for the shared screen and each player. Submission measures CPU work up to the end of the view. GPU draws count submitted calls. Timings overlap when layout shapes text or painting fills the atlas. Compare deltas over the same number of frames and exclude warm-up.

## Build both screens from the terminal

To repeat the setup from an empty folder, use these commands in order. The 2D template provides the Sprite node. The HUD reads the Health on that same node. The menu has its own node so closing it keeps the health bar visible.

```sh
aego new radio --template 2d
cd radio
aego ui create assets/hud.aeui --template hud
aego scene add-comp scenes/main.aescene Sprite gameplay.Health
aego scene add-comp scenes/main.aescene Sprite gameui.UIRoot
aego scene set scenes/main.aescene Sprite gameui.UIRoot.document assets/hud.aeui
aego ui create assets/pause.aeui --template pause
aego scene add-node scenes/main.aescene Menu
aego scene add-comp scenes/main.aescene Menu gameui.UIRoot
aego scene set scenes/main.aescene Menu gameui.UIRoot.document assets/pause.aeui
aego check .
aego edit .
```

Play the scene. The HUD shows **HP  3**. Click an empty part of the Game View to capture input. Use **Shift+Esc** to return input to the editor. Click **Pause**, check that **Resume** has focus, then press Enter. Stop Play before modifying the source. Set **Health → Max** on Sprite to 5 and play again. The label and the bar now use the new value. For a standalone build run `aego export . --release --target host --out ../radio-host` in the project folder.

If your game uses on-screen buttons for all actions, choose **Web touch without virtual gamepad** under **Project Settings → Project → Window** and export again. Try this with the two replies in `examples/last-signal`. The exported page sends touches directly to the screen controls. Existing projects keep the virtual pad by default.

The standard web launcher reserves 48 CSS pixels at the top for its controls. Keep interactive elements inside the safe rectangle. For a custom launcher set the CSS property `--aego-ui-top` on the document root to the height occupied by its toolbar. Device insets still apply. The game camera uses the full canvas.
