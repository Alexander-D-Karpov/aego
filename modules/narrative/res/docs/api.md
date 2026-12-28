---
id: aego/dialogue
summary: Offer a choice to a player and react to the answer.
---

See [how to trigger a cutscene from a reply](ref:first-story) and grant a reward even if the player skips the scene.

Create a dialogue graph in **Assets** and select the **Two replies** preset. Its reply IDs are `yes` and `no`. Drag a node to move it, scroll to zoom and press the middle mouse button to pan. Moving a node keeps the order of replies.

1. Add three buttons to a [game screen](ref:game-screens).
2. Set their actions to `talk`, `yes` and `no`.
3. Attach this script to the node with UI Root.
4. Assign the graph to **Graph**.
5. In Play, press the first button and choose a reply.

```aes check
package demo

import "aego/dialogue"

script Radio {
    @export var Graph AssetRef<Dialogue>
    @persist var session int
    @persist var accepted bool
    var offer int

    func OnUIAction(action string, player int) {
        if action == "talk" && session == 0 {
            session = dialogue.Start(Graph, "start", player)
            return
        }
        if action == "yes" || action == "no" {
            dialogue.Choose(session, offer, player, action)
        }
    }

    func OnDialogue(run int, token int, phase string, point string) {
        if run != session || token != dialogue.Token(run) { return }
        if phase == "choice" { offer = token }
        if phase == "end" { accepted = dialogue.Result(run) == "accept" }
    }
}
```

The first reply sets `accepted` to true. The second leaves it false. Restart Play to try the other branch.

## Edit and test a branch

Select the entry, choose its outgoing edge, pick **Line** and click **Insert**. Enter a translation key in **text** and press Enter. Switch to **Test route**, click **Start** and follow the transition to the choice. Answer the question, go back one step and choose the other reply. To test a command, select the success or failure edge. The preview keeps its own facts and never runs game commands.

In **Edit**, hold Shift to select several nodes. Move them together and undo the drag in one step. Use **Move up** on a reply to change its position in the list. If you paste nodes into a different file, choose the destination of any outgoing edges that leave the copied branch. Include called entries and any nodes used in `visited` conditions. A node with the same ID in a different graph has its own visit history. Check for repeated commands before saving.

Try **Conditional dialogue** in a new file. Set `station.power` in the test panel and start again. **Check** explores the reachable outcomes up to the displayed state limit. **Replay** retests the recorded decisions and initial values against the current document. Removing a chosen reply stops the replay at the changed step.

Open **Variables** to declare a fact, set its type and scope, and choose its default. Add a Branch to the graph. Choose **Visited node** to test the route, or **Compare a variable** to compare a fact against a constant or a compatible variable. Wrap the test in **All conditions**, **Any condition** or **Not**. Use **Add condition** to extend a group. These edits also work for reply visibility and availability. You can undo each change.

The graph and its source tab share Undo and Redo. When a recovered draft differs from the file on disk, the source tab pauses saving. **Reload** reads the disk version and discards the draft. **Keep mine** unlocks the draft. Undo once to inspect the disk version, then Redo to return to your draft before saving.

## Responses

Start takes an entry name and a local player from 0 to 3. Keep the returned run ID on the node that started the dialogue. OnDialogue supplies a new token for each prompt. Keep this token with the buttons so that a late click cannot answer the next question.

Use Phase to check the current step. For a line, translate Text with [ui.Translate](ref:aego/ui) and call Advance to continue. For a choice, use Count and read ChoiceID and ChoiceText at each index starting from zero. Give Choose the reply ID and the player who confirmed it.

In local co-op, call `dialogue.Transfer(run, token, from, to)` when control of the radio moves to another player. Only a line or a choice can move. The destination must be free. On success, discard the old buttons and wait for OnDialogue with the new token. The conversation keeps its place and reads the new player's facts. On failure, the original player keeps control.

## Commands and saves

A running conversation keeps the graph it started with. Save an edit and start a new conversation to try it. A failed import leaves the last working graph in use and blocks release export until you fix the source.

An action node calls OnDialogueCommand with the run, token, command and argument. Call Resolve once with true for success or false to follow the failure branch. Cancel closes a conversation without completing a pending command.

A command is tied to the script generation that received it. If its handler disappears or the scripts reload during the request, the action follows the failure edge. Replies from the previous generation are ignored.

In a coroutine, use `yield dialogue.Wait(run)`. This waits through choices, transfers and voice changes. When it resumes, check `dialogue.Phase(run)` before reading `dialogue.Result(run)`. A cancelled or failed conversation has no successful result. A handle obtained after completion resumes on the next frame. Save the run ID and reacquire the wait after loading.

For a Go extension, call `sdk.NarrativeOf(ctx).Begin(owner, graph, "start", 0, sdk.DialogueBool("powered", true))` with a `sdk.DialogueRef`. Read `Prompt` and keep its token. Use `Advance`, `Choose`, `Deliver`, `Transfer`, `Resolve` or `Cancel` for that prompt. Parameter constructors are DialogueBool, DialogueInt, DialogueFloat and DialogueText. In a native script binding, get the service with `sdk.ScriptNarrative(ctx)`.

Run `go test ./tests/integration -run TestDialogueProjectSDK` in the engine checkout. The example in `examples/story-relay` supplies a power check, simulates both switch outcomes with `sdk.PreviewDialogue` and turns a scene node in Play. Include the project module in your build to use its bindings. The stock Last Signal project uses only built-in modules.

Use [game saves](ref:aego/save) to resume a conversation. Mark the run ID with `@persist`. The loaded prompt gets a fresh token. Changing a command or a destination can prevent an older save from loading.

## Call a drone in a streamed district

In `examples/topdown`, walk north from the west cache to the blue relay. Listen for the pulse that enters on the next beat. The hero carries the listener. The cache sends music to a hall, while the relay sends it to a tunnel. The send fades over the last 0.8 world units at the edge.

Press E or gamepad A to call the survey drone. While its reply is visible, press F5. Go to the east cache and press F9. The north relay loads again and the drone resumes its line. Press the same call button to acknowledge it. Leaving the loaded area ends the conversation. The next visit uses the same music player.

For a streamed actor, the save contains both its instance and node IDs. The subtitle clock waits during activation. A missing owner in a regular scene is an error. A different placement cannot inherit the pending conversation.

## Conditions and time

A choice can hide an option with `visible` or leave it on screen with an `enabled` test and a translated `reason`. Read ChoiceReason at the same index as ChoiceID. An empty key means the offered answer is available. If a fact changes, replace all buttons on the next OnDialogue event. The old token expires. With no available answers, execution follows `fallback`.

This example spends a fuse only if the player has one. Both buttons can use the same UI handler. Here the fallback leads to the second ending automatically.

```aetext
dialogue version=1 {
  variables=[{name="station.fuses" type="int" scope="global" default=1}]
  entry id="open" {name="start" next={id="request" to="ask"}}
  choice id="ask" {
    ticks=300 timeout={id="expired" to="off"}
    fallback={id="empty" to="off"}
    option id="yes" {
      text="radio.connect" once=true
      enabled={var="station.fuses" op="ge" value=1}
      reason="radio.noFuse"
      next={id="accept" to="pay"}
    }
    option id="no" {text="radio.ignore" next={id="decline" to="off"}}
  }
  add id="pay" {var="station.fuses" value=-1 next={id="sent" to="on"}}
  end id="on" {result="accept"}
  end id="off" {result="decline"}
}
```

Use `save.GlobalInt("station.fuses", 1)` to read the same fact from script. A player fact has the prefix `player.0.` for player zero. Session variables survive calls. Locals and read-only parameters get a fresh frame on each call. An integer may be converted to a single-precision float. An integer overflow or a nonfinite sum stops the current chain before it writes any facts.

Waits use fixed ticks. An input on the last tick wins. A wait with an event and no timeout lasts until the event or cancellation. Read Event to discover its ID. Call Signal with the run, token, player and event. With a `receive` variable, send its value with SignalInt, SignalBool, SignalFloat or SignalText. For example, a wait with `event="access" receive="granted"` takes `dialogue.SignalBool(run, token, player, "access", true)` when granted is a writable boolean. A stale token, wrong payload type or different event leaves the wait intact.

To test a route in Go, call `Graph.Explore` with trial facts, a seed and a state budget. Pass the returned steps and corresponding trial to `Graph.Replay`. The search uses isolated storage. A missing transition in a limited search can still be reachable.

## Speakers and translations

Select a line and click **+ Speaker**. Give the role a stable ID such as `mira`, a display name key such as `radio.operator`, a position and an orientation. Editing the role updates all its lines in one undo step. Choose **Narration** to clear the speaker from the selected line. Copying a branch to another document includes its roles. The editor reports a conflict if the destination uses an ID with different settings.

Import an image and choose **+ Portrait** to define `neutral` first. You can then add other expressions, assign an animation clip to each and select an expression on the line. A missing expression generates a warning and falls back to neutral. The graph includes the image and animation in its export dependencies.

On an **Image** in your UI document choose **Speaker portrait**. Use `active` for a single portrait, or `left`, `center` or `right` for a specific placement. Assign a speaker to the question to keep them visible while awaiting a reply. The screen reads the conversation of its model node or the UI root. A personal HUD uses its seat. A shared screen needs a single conversation on that owner. Empty or ambiguous slots clear the previous sprite.

A portrait clip samples the root sprite track at the current line time. Other tracks and events have no effect on the scene. The portrait keeps animating while you choose a reply. Reduced motion uses the static image. Keep a static sprite in the document to preview its dimensions in the editor.

Click **Lines** to see the text keys and English and Russian translations. Click the ID to locate the line or choice, or click the key to open its translation. Find also searches unsaved translations. The translation catalog lists lines, options, locked hints and speaker names among the uses of a key.

To change an expression during speech, open **Subtitles**, position the playhead after the start and use **Set expression**. The arrow buttons seek to adjacent markers. At a marker, choose another expression or delete the marker. Change the starting expression in the graph. Each change uses the same Undo history. Switching to a different speaker clears the previous speaker’s markers.

In source, `expressions=[{at=105840000 emotion="neutral"}]` switches at 1.5 seconds. Times are positive, increasing media ticks (70,560,000 per second). A line supports 128 markers. Each marker restarts the selected clip. Replay restarts both captions and expressions while leaving the answer deadline unchanged.

During a line, `dialogue.Speaker(run)` identifies the role, `dialogue.SpeakerName(run)` returns its translation key and `dialogue.Emotion(run)` reports the resolved expression. For narration or outside a line these return empty strings. In **Last Signal**, change the language while Mira speaks. The label updates without restarting the conversation.

## Arrange a conversation

Choose **Empty graph** to start with a single entry and exit. Select the entry, insert a line, assign the speaker and insert a choice on the line's outgoing edge. Insert an **End** on the first answer edge and change its result. The other answer still uses the original exit. Save the graph and try each reply in **Test route**.

With the graph tab focused, move between nodes with the arrow keys. Press **F** to fit, **L** for the line sheet, **/** to search and **Space** to fold the selection. Use **Shift** while clicking to select multiple nodes, then press **G** to name their frame. **N** adds a comment to the current node. Clear a name or comment to remove it. **D** duplicates the selection. Comments and frames travel with the source. The last selected node, zoom, pan, folded cards and line sheet stay in your project's local editor settings.

## Trace a decision

Choose **Test route** and a player. Select **EN** or **RU** to read the open translation table. **ID** keeps reply identifiers visible. **Start here** uses the selected node with the current inputs, an empty call stack and no previous visits. To inspect a return, start at its caller instead.

Use **Step through nodes** to inspect the recorded route. Each stop shows the evaluated conditions, outgoing edge, call depth and changes to facts or local variables. Set **Break at** on a node or enable **Break on conditions** and replay the route. **Continue** finds the next stop. **Step out of call** follows the recorded return. **To preview** returns to the last decision. **Previous step** restores the earlier test state so you can pick another reply.

An action needs a simulated outcome in the test panel. Select the outgoing edge for success, failure or timeout. A failed chain rolls back its writes. The trace still shows the attempted changes. While playing, **Live game** shows the actual owner, node, waiting operation and available replies for the selected player. Return to the game to answer.

To test a wait, send the event with its sample value or take the timeout edge. For booleans and enumerations, **Check** tries every value separately. For other types the search uses the declared default. Enter another value in the test panel to follow a specific path. **Replay** checks both the event name and the recorded payload.

### Edit a connection

Click a square on the right edge of a node or select an outgoing edge and press **P**. Type a node type to insert it or find an existing destination by name or ID. **Call** adds a new entry and return together. Follow **Go to called entry** to edit that branch. Declare a parameter in **Variables**, then select it on the call to pass a literal or a compatible variable. Leaving it off uses its default.

Insert **Switch** to compare a variable with distinct values. The default edge handles any remaining value. On a **Wait**, use ticks for a delay or enable **Wait for event** and choose a writable variable for its payload. Choices, commands and event waits can have a **Timeout edge**. Set its duration in fixed ticks and connect it to the fallback path you want.

## Reveal a line

Bind a label's text to the string parameter `message`. Find the label with `ui.TextTarget(root, "message")` and check `ui.Valid`. The lookup fails when a subtree has multiple labels for the same parameter. Give each role its own parameter or narrow the lookup to one subtree.

Set the entire translated string once with `ui.SetText`. Count it with `ui.Graphemes`. Call `ui.Reveal(label, count)` as the line progresses and pass −1 to show it immediately. Line breaks, alignment and focus stay in place. The renderer shows a ligature as a unit. For scripted pauses and emphasis, `examples/last-signal` uses `ui.TypeLine` and passes elapsed microseconds to `ui.LineTime`. A language change preserves the fraction of the reading time that has elapsed. A fully visible line stays visible. Calling `ui.Reveal` returns the label to manual mode and removes the emphasis. Pressing the action during typing reveals the text. A separate press continues the dialogue.

## Time subtitles to a line

Open the Yard scene in `examples/last-signal`. The cart's passive notice uses `worldAnchor=true` to follow the speaker. The second UI Root uses a label with `captionRegion=bottom` for subtitles. Change the style on that label to theme the captions inside the safe area. A screen reader gets the active translated cue for that screen’s player. If you set an explicit accessible name, the cue becomes its value. No caption label is exposed between cues.

Open **Operator** in `examples/last-signal`. Select **Restore power** and choose **Subtitles**. Add a cue at zero. It uses the line’s translation key. Click halfway across the cue and split it. Change the second key with **Edit**, or keep the same key and join the pieces again. Join requires two adjacent cues with the same content and metadata. Undo restores their original IDs.

Choose the unit next to the language. Click the ruler to snap to a sample or frame, or step one unit in either direction. **Mark** remembers the cursor. **Start here** and **End here** trim the selected edge. Shift-click to select a group, then click a blank part of the ruler and use **Move here**. The last selected cue anchors the move. Overlaps in the same region are rejected. Separate the speech and the sound description by putting one at the top.

The first fixed tick of a line is time zero. A cue includes its start and excludes its end. Preview uses the editor clock. Game UI draws speech and sound descriptions according to the player’s settings even when the mixer is silent. A new line ends the previous track. Save, load and rewind preserve the position within the line.

### Exchange timed text

Select the language, then **Export VTT** or **Export SRT**. Use a new path inside the project. Review the fields that the file will omit. Timestamps are rounded independently to the nearest millisecond. A halfway value rounds up. A cue that would become empty blocks export.

- WebVTT supports named cues, plain UTF-8 text and one voice per cue. Use the WEBVTT header and a blank line. Tags other than the voice wrapper, styles and positioning directives are rejected.
- SRT uses consecutive numbers from 1, a comma before milliseconds and plain text. Keep the adjacent `.srt.ids.json` file with the same numbering. If you reorder cues, update the mapping too.
- Import replaces the current line’s cues after confirmation. Existing IDs keep their style, region, priority and sound category. A new cue must match a unique string in the selected language. Add missing strings to the translations table first. Resolve ambiguous matches by assigning the ID of the corresponding cue.

## Record a line in two languages

Open the **Recordings** tab of a dialogue with a project translation table. Export CSV or JSON and keep the graph ID, LineID, key, locale and both revisions. The same sentence can belong to several lines. Each gets its own filename. Record the requested clips and import them in **Assets**. Choose **Import…**, enter the sheet path and the folder of imported clips, then inspect the proposed assignments. **Assign** adds the new takes together in one Undo step. Another import preserves previous assignments. A change to the text, translation, speaker, emotion or direction marks the returned take as stale. Check its status and export an updated sheet before recording it again.

Choose a take by name to make it active for that language. **Listen** previews its audio, **Audio Editor** opens the clip and **Subtitles** opens its timing alongside the waveform. Select a cue and press **Listen to cue** to play the interval from its first sample up to the end boundary. The editor limits an audition to 60 seconds and 16 MiB of decoded samples. Check wrapping in Play with the intended font, scale and viewport.

The player tries active takes in the project's language fallback order. A language switch changes the displayed text immediately. The current take finishes in its original language. The next line uses the new preference. `dialogue.VoiceLanguage(run)` reports the language that started. An empty string means no recording started. If an accessibility reader is available it can read a complete translated sentence when there is no recording. Loading a save restores the subtitle clock without replaying the sentence. Call `dialogue.RestartVoice(run, token, player)` to replay it explicitly. Subtitles restart with the new take. The response deadline stays the same. Listening again issues no commands or rewards.

In **Last Signal**, answer the call, switch languages during Mira's first line and look at the language next to **Replay**. Press it once to hear the new take.

## Share a decision on Signal Station

From the engine checkout run `go run -tags aego_nonative ./tools/stationradio/cmd ../NightWatch`. Open the new project and choose the mixed crew or two controllers. Join using Enter then Space on the keyboard, Start then A on each pad.

- Press Q or LB for a private call. Only your HUD displays the message and the other pilot can still steer. Press again to acknowledge.
- The session owner can press E or RB to call the crew. Steering stops for both pilots. The leader sends with Q or LB and waits with E or RB. Disconnect the leader's controller while both choices are visible. The same choice now names the new leader. Only their answer is accepted.
- With the call closed, press V or Y to change the layout. Repeat in shared, vertical and horizontal layouts.

Edit `watch.aedialogue` for the choices and `link.aesequence` for the short rotation of the pilot or gate. The original `examples/ui-coop` project is unchanged.

## Read a conversation again

`dialogue.HistoryCount(run)` counts the last 64 presented lines and accepted replies in one run. Index 0 is the earliest retained entry. For each index, pass `run, index` to `dialogue.HistoryText` and translate the returned key. Use `dialogue.HistorySpeaker` for the name key. A nonempty `dialogue.HistoryAnswer` identifies a reply, even when two options have identical wording. Narration has no speaker or reply ID. Out-of-range reads return empty strings.

History saves node and answer IDs. A language change uses the current translations. Loading a save, transferring control and rewinding restore the available entries. Reading one leaves the active token, commands and timers alone. Starting another run on that seat replaces the log. In **Last Signal**, the receiver keeps up to 64 speaker and text keys from the latest conversation that contained a line or reply. Switching on a relay does not clear this list. Open **Log** to read it, newest first. Save, load and switch languages to read the same exchange in translation.

With a speech provider installed via `GameUI.SetSpeech`, a recorded line clears queued announcements and takes priority across the shared output. If no take starts, the provider receives the full translated sentence once. When a choice opens, the provider announces the focused reply. Set `accessibleKey` or `accessibleName` to override a button's visible label.

## Reading settings

The **Accessibility** category stores three profile settings for dialogue screens. In `examples/last-signal`, **Reading** opens the settings. The script reads `settings.GetInt("narrative.rate")` for `ui.TypeLine` (0–240 graphemes per second, default 34, zero reveals immediately). `narrative.auto` starts off. When it is on, `narrative.hold` sets a pause of 500–20,000 ms after the text is visible, initially 2,500 ms. The example also waits for its four-second recording window. It queues **Continue** through `ui.QueueButton` so the input track remembers the accepted tick. It never queues a choice. On a custom screen, use separate actions to reveal and to continue so a change in speed cannot turn one into the other.

## Bind a custom screen

In a dialogue with a `screen` reference, add `presenter={message="body" speaker="name" advance="next" answers=["yes","no"]}`. Bind the text of one label to the **body** parameter. To display the speaker, bind a second label to **name**. You can omit the speaker role. Supply one **OnUICommand** button for each action, with text and payload parameters. Bind payloads to the current presentation token and include the stable answer ID for each choice. Reserve enough buttons for the largest choice and hide unused ones. See `examples/last-signal/assets/operator.aedialogue` and `receiver.aeui` for the two-answer layout.

Element names and nesting can change. Each action must occur exactly once in the expanded screen. Mount the document on a visible UI Root on the session owner. Choose **Player −1** for shared play or the slot that owns the dialogue. A missing role or a wrong slot prevents start or transfer. Headless drivers may supply their own template through `dialogueui.View`. Graphs without a role map still support script-only presentation.

### Start a cutscene from an action

Select an Action in the graph. Choose the asset in **Wait for sequence**. The film icon marks the link. The command handler reads `dialogue.RequestedSequence(run, token)`, passes the reference to `sequence.Prepare`, binds actors and calls Play. Keep the command pending until the sequence reports its outcome. Resolve it once, including on cancellation. See [the reverse call](ref:aego/sequence) for a question that pauses a film.

The field `sequence=asset("15e10000000000000000000000000002")` includes the timeline in prepared dependencies. An expired token or a different owner returns an empty reference. The link checker follows explicit links, subroutine calls and reachable branches. It cannot infer a wait hidden entirely in custom script code.
