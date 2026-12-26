package narrative

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

func installSequence(m *bind.Module) {
	bind.Func2(m, "DialogueRun", func(c *bind.Ctx, id, token int64) int64 {
		x := Of(c.World).showing(c.Node, id)
		if x != nil && token > 0 && x.token == token {
			return x.dialogueRun
		}
		return 0
	}, bind.Params("run", "token"), bind.Doc("DialogueRun identifies the conversation already opened by the pending request, including after a save is loaded. Zero means no conversation has started."))
	bind.Func3(m, "StartDialogue", func(c *bind.Ctx, run, token, player int64) int64 {
		if player < 0 || player >= 4 {
			return 0
		}
		id, err := Of(c.World).StartRequestedDialogue(c.Node, run, token, int(player))
		if err != nil {
			return 0
		}
		return id
	}, bind.Params("run", "token", "player"), bind.Doc("StartDialogue opens the entry linked to a waiting request for this player once. Returns zero if stale, unavailable or already dispatched. Use sequence.Resolve to report the outcome."))
	bind.Func3(m, "Prepare", func(c *bind.Ctx, timeline asset.Ref[asset.Sequence], quest, attempt string) int64 {
		id, err := Of(c.World).createSequence(c.Node, timeline.ID, quest, attempt, nil, true)
		if err != nil {
			c.FailErr(err)
		}
		return id
	}, bind.Params("timeline", "quest", "attempt"), bind.Doc("Prepare reserves a run for this node without advancing the timeline. Keep the same quest and attempt IDs for retries."))
	bind.Func3(m, "Bind", func(c *bind.Ctx, id int64, role string, node scene.NodeHandle) bool {
		return Of(c.World).bindSequence(c.Node, id, role, node)
	}, bind.Params("run", "role", "target"), bind.Doc("Bind assigns an enabled node to a declared role before playback. Returns false for an incompatible target."))
	bind.Func1(m, "Play", func(c *bind.Ctx, id int64) bool {
		if err := Of(c.World).startPrepared(c.Node, id); err != nil {
			c.FailErr(err)
			return false
		}
		return true
	}, bind.Params("run"), bind.Doc("Play checks all required roles and schedules the first markers for the next fixed step."))
	for _, q := range []struct{ name, verb, doc string }{
		{"Stop", "cancel", "Stop cancels playback on the next fixed step. Already committed groups remain in the save."},
		{"Pause", "pause", "Pause freezes this run without pausing the world."},
		{"Resume", "resume", "Resume continues from the suspended cursor."},
		{"Skip", "skip", "Skip advances to the end or next decision. Required actions still run and external requests must be confirmed."},
	} {
		bind.Func1(m, q.name, func(c *bind.Ctx, id int64) bool { return Of(c.World).ControlSequence(c.Node, id, 0, q.verb, "") }, bind.Params("run"), bind.Doc(q.doc))
	}
	bind.Func3(m, "Choose", func(c *bind.Ctx, id, token int64, answer string) bool {
		return Of(c.World).ControlSequence(c.Node, id, token, "choose", answer)
	}, bind.Params("run", "token", "answer"), bind.Doc("Choose accepts a listed answer once for the current choice token."))
	bind.Func3(m, "Resolve", func(c *bind.Ctx, id, token int64, success bool) bool {
		verb := "fail"
		if success {
			verb = "accept"
		}
		return Of(c.World).ControlSequence(c.Node, id, token, verb, "")
	}, bind.Params("run", "token", "success"), bind.Doc("Resolve confirms a request after the destination is ready. Report false to expose a retry."))
	bind.Func2(m, "Retry", func(c *bind.Ctx, id, token int64) bool {
		return Of(c.World).ControlSequence(c.Node, id, token, "retry", "")
	}, bind.Params("run", "token"), bind.Doc("Retry resumes a failed action or resends the same request with a fresh token."))
	bind.Func1(m, "Position", func(c *bind.Ctx, id int64) int64 {
		if st, ok := Of(c.World).SequenceState(c.Node, id); ok {
			return int64(st.Cursor)
		}
		return -1
	}, bind.Params("run"), bind.Doc("Position returns the timeline cursor in ticks at 70560000 ticks per second. An unknown run returns -1."))
	bind.Func1(m, "Token", func(c *bind.Ctx, id int64) int64 {
		if x := Of(c.World).showing(c.Node, id); x != nil {
			return x.token
		}
		return 0
	}, bind.Params("run"), bind.Doc("Token returns the current decision or request token. Zero means no reply is expected."))
	bind.Func1(m, "Phase", func(c *bind.Ctx, id int64) string {
		x := Of(c.World).showing(c.Node, id)
		switch {
		case x == nil:
			return ""
		case x.prepared:
			return "prepared"
		case x.paused:
			return "paused"
		case x.fault != "":
			return "error"
		case x.score.Unscaled() && x.run.PendingTick():
			return "pending"
		default:
			return string(x.run.Snapshot().Phase)
		}
	}, bind.Params("run"), bind.Doc("Phase returns prepared, play, paused, pending, choice, request, failed, error, completed or cancelled for the owner."))
	for _, q := range []struct{ name, doc string }{
		{"Marker", "Marker returns the current blocking marker ID or an empty string."},
		{"RequestKey", "RequestKey identifies one external operation across retry and restore. Use it to recognize a previously completed request."},
		{"Target", "Target returns the requested destination or the name of the pending choice."},
	} {
		bind.Func1(m, q.name, func(c *bind.Ctx, id int64) string {
			if x := Of(c.World).showing(c.Node, id); x != nil {
				if b, ok := x.run.Pending(); ok {
					switch q.name {
					case "Marker":
						return b.ID
					case "RequestKey":
						return b.Ticket.Key
					default:
						return b.Target
					}
				}
			}
			return ""
		}, bind.Params("run"), bind.Doc(q.doc))
	}
	bind.Func2(m, "ChoiceID", func(c *bind.Ctx, id, index int64) string {
		if x := Of(c.World).showing(c.Node, id); x != nil && index >= 0 {
			if b, ok := x.run.Pending(); ok && index < int64(len(b.Choices)) {
				return b.Choices[index]
			}
		}
		return ""
	}, bind.Params("run", "index"), bind.Doc("ChoiceID returns the answer ID at a zero-based index. An empty string ends the list."))
	sample := func(c *bind.Ctx, id int64, track string) sequence.Sample {
		s := Of(c.World)
		if s != nil {
			s.samples = s.SequenceFrame(c.Node, id, s.samples)
			for _, v := range s.samples {
				if v.Track == track {
					return v
				}
			}
		}
		return sequence.Sample{}
	}
	bind.Func2(m, "Clip", func(c *bind.Ctx, id int64, track string) string {
		return sample(c, id, track).Clip
	}, bind.Params("run", "track"), bind.Doc("Clip returns the active clip ID on a track, or an empty string in a gap."))
	bind.Func2(m, "CaptionKey", func(c *bind.Ctx, id int64, track string) string {
		v := sample(c, id, track)
		if v.Kind == "subtitle" {
			return v.Key
		}
		return ""
	}, bind.Params("run", "track"), bind.Doc("CaptionKey returns the current subtitle's localization key or an empty string outside a subtitle clip."))
	bind.Func2(m, "Value", func(c *bind.Ctx, id int64, track string) float32 {
		return sample(c, id, track).Value
	}, bind.Params("run", "track"), bind.Doc("Value reads the current keyframe value of a track. Check Clip first to distinguish a gap from zero."))
}
