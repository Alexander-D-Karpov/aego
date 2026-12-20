---
id: aego/sequence
summary: Play a timeline, stop at a decision and keep the chosen outcome.
---

Assign a sequence with one required actor role `Mira` and a choice containing `seal`. Put this script and two UI buttons on the same UI Root owner. Give the buttons the actions `skip` and `seal`. Press Skip before the question. Playback waits for your answer. Press Seal to continue.

```aes check
package demo

import "aego/sequence"

script Airlock {
    @export var Timeline AssetRef<Sequence>
    @persist var run int
    var prompt int

    func Ready() {
        run = sequence.Prepare(Timeline, "relay", "first")
        if sequence.Bind(run, "Mira", node) {
            sequence.Play(run)
        } else {
            sequence.Stop(run)
        }
    }

    func OnSequence(id int, token int, phase string, target string) {
        if id == run && phase == "choice" { prompt = token }
    }

    func OnUIAction(action string, player int) {
        if action == "skip" { sequence.Skip(run) }
        if action == "seal" { sequence.Choose(run, prompt, "seal") }
    }
}
```

A node owns one active run. Up to four owners can play at once. Bind every required role before Play. Times are integer ticks at 70,560,000 per second. A clip includes its start and excludes its end. Read Clip and Value to display the current pose without triggering events.

**Saving and retrying.** Persist the run ID. The current request receives a fresh token after loading, so an old button cannot answer it. For an external request, record RequestKey at the destination and call Resolve only after activation. On failure, pass false and use Retry with the new token. Keep the quest and attempt IDs unchanged when retrying a reward. A different timeline revision requires migration of the save.

Skip runs required groups in authored order. Stop cancels playback and keeps committed facts. Pause holds this timeline while other actors continue to play.
