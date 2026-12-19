---
id: game-screens
title: Game screens and button actions
icon: panel.game
group: gameplay
order: 46
---

# Game screens and button actions

Open **examples/ui-coop** and play the main scene. Click **Right** to move the marker. Press Tab and Enter to move it back. The outline shows which button receives Enter. The scene listens for one action when you release the pointer over the same button. Drag away before release to cancel.

## Change a button

1. Open **assets/console.aeui** in Assets. Click the left button on the canvas.
2. Change **Text** to **East** and **Action** to **right**. The label is for the player. The action is the string sent to the script.
3. Start Play and press Enter once. The left button now moves the marker to the right. Stop and undo twice to restore both settings.
4. Save the document and reopen it. Its IDs remain stable when you rename a button. The current focus and pressed state belong to Play.

In a new project, use **Create → Game screen (.aeui)** and choose a path under assets. Drag the file onto a 2D scene to add a node with a UI Root. You can also add the component to an existing node and choose the document in the Inspector. Attach a script to that node and handle `OnUIAction(action string, player int)`. See the Console script in the example. Use the action name **start** for the starter button. Scene commands reach the script on a fixed tick.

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

For images choose native, contain, cover, stretch or nine in imageMode. Supply slice as four whole source pixels in left/top/right/bottom order. A small destination shrinks opposite borders proportionally. Set flipX or flipY to mirror the source. Use pixelArt for nearest filtering. Atlas crops use the original untrimmed bounds. This profile uses axis-aligned atlas regions.

## Supply a font

Place a single-face TTF or OTF beside a matching notice such as NotoSansArabic-Regular.ttf.license.txt. Keep the generated .meta with the font. Reference the font asset in a label and set language, rtl and wrapText where needed. The importer retains substitutions and outlines in AEFN so the game needs no system font. An outline face can be up to 24 MiB. A world can cache 32 faces totaling up to 64 MiB and four 1024 × 1024 glyph pages. The default UI font is a baked bitmap. The example uses an unmodified [Noto Sans Arabic](https://github.com/notofonts/arabic) under the [SIL Open Font License](https://openfontlicense.org/).
