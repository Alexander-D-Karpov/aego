---
id: aego/dialogue
summary: Offer a choice to a player and react to the answer.
---

Create a dialogue graph in **Assets**. The starter graph offers two replies, `yes` and `no`. Drag a node to move it, scroll to zoom and press the middle mouse button to pan. Moving a node keeps the order of replies.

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

## Responses

Start takes an entry name and a local player from 0 to 3. Keep the returned run ID on the node that started the dialogue. OnDialogue supplies a new token for each prompt. Keep this token with the buttons so that a late click cannot answer the next question.

Use Phase to check the current step. For a line, translate Text with [ui.Translate](ref:aego/ui) and call Advance to continue. For a choice, use Count and read ChoiceID and ChoiceText at each index starting from zero. Give Choose the reply ID and the player who confirmed it.

## Commands and saves

An action node calls OnDialogueCommand with the run, token, command and argument. Call Resolve once with true for success or false to follow the failure branch. Cancel closes a conversation without completing a pending command.

Use [game saves](ref:aego/save) to resume a conversation. Mark the run ID with `@persist`. The loaded prompt gets a fresh token. Changing a command or a destination can prevent an older save from loading.
