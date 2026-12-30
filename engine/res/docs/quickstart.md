---
id: quickstart
icon: play.start
group: start
title: Your first project
summary: Create a 2D project, attach a script, save your work and run an exported game.
order: 1
style_allow: [agent]
---
# Your first project

[Install the desktop editor](ref:install) to follow this guide. You’ll make a square spin, move it with the keyboard and run the game in a browser.

## 1. Create a project

Open Aego and click **New Project**. Select **2D**, name the project `hello`, choose a folder and click **Create**. The main scene opens with two nodes, **Camera** and **Sprite**.

## 2. Look around

Select **Sprite** in the Hierarchy on the left. The Inspector on the right shows its components and fields. In the Scene view, scroll to zoom in on the orange square. Press **Play** (Ctrl+P) to see the scene through **Camera**, then **Stop** to return to editing.

## 3. Make it move

In Assets, right-click the `scripts/game` folder and choose **New → Script…**. Name the script `Spinner` and click **Create**. Replace the contents of the new file with this code.

```aes check
package game

script Spinner {
	func Update(dt float) {
		node.SetRotation(node.Rotation() + dt)
	}
}
```

Save with Ctrl+S. Select **Sprite**, click **Add Component** in the Inspector, type `spinner` and choose **Spinner**. Press **Play**. The square should rotate.

With the game running, change `node.Rotation() + dt` to `node.Rotation() + dt * 3` and save. The square should spin three times as fast. If it keeps the old speed, check **Problems** for script errors. Press **Stop** before editing the scene.

## 4. Add control

Replace the contents of `Spinner` again. This version moves the square along the X axis.

```aes check
package game

import "aego/input"

script Spinner {
	func Update(dt float) {
		p := node.Position()
		p.X += input.Axis("Move") * 5 * dt
		node.SetPosition(p)
	}
}
```

Save the script and press **Play**. Click the Game view to give it keyboard focus. Hold A or D, then try the left and right arrows. The `Move` action also reads the left stick on a gamepad. Check its bindings in **Project Settings → Input**.

## Save your work

Press **Stop**, select the scene tab and save with Ctrl+S. The scene stores the link to **Spinner**. The position you reached in Play is temporary.

Keep `scripts/`, `scenes/` and `assets/` in the project. Keep each source file together with its `.meta` file so references still resolve.

Close the scene and reopen it. Select **Sprite** and check that **Spinner** is still attached. Press **Play** and move the square a short distance.

## 5. Rewind it

Press F6 to pause. Drag the playhead at the bottom of the Game view to an earlier point in the recorded history. Watch the square return to its earlier position. Press F7 to advance one fixed tick, then stop the game.

## 6. Export it

Open **File → Export…**, select **Web**, choose an output folder and click **Export**. Click **Run** to serve the folder locally and open the game in your browser. Click the game and check that the movement keys work.

When publishing, copy the whole output folder to an HTTP server. Opening `index.html` directly from disk can prevent the browser from loading the game. See [export commands and checks](ref:cli) to build from a terminal.

## Where to go next

- [Build a platformer](ref:platformer) with a player, a camera and an enemy.
- [Use the editor](ref:editor) to select nodes and edit their components.
- [Learn Aego Script](ref:language) to add fields and functions to your scripts.
- [Review proposed scene changes](ref:agents) in the Agent panel.

## Try a component on your phone

Open [Particle System 2D](ref:particles.ParticleSystem2D) and tap **Try it**. Swipe vertically over the scene to scroll the article. Swipe inside the Inspector to browse properties. Drag **Rate** horizontally to change the spark count. The left and right arrows in the toolbar undo and redo your edits.

Tap **X** below the scene to clear the fountain, then **R** to restart it. In **Experiment**, choose a test and tap **Run from start**. This replaces your edits, so download the current project first if you want to keep them.

## Save a Try it project

Run the example, edit a property in the Inspector and click **Download current project**. Extract the ZIP and open its project in Aego. The entry scene contains the authoring settings captured when you clicked, alongside the original scripts, assets and metadata. **Download original project** gives you the starting configuration.
