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
