package narrative

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/script/bind"
)

func installScript(m *bind.Module) {
	bind.Handle(m, "Completion", true, func(id uint64) completion { return completion(id) }, func(c completion) uint64 { return uint64(c) }, bind.Doc("Completion is a wait for one conversation. A completed or absent run resumes on the next frame."))
	bind.Func1(m.Registry().HandleMethods(ScriptModule+".Completion"), "Done", func(c *bind.Ctx, key completion) bool {
		s := Of(c.World)
		return s == nil || !s.awaiting(uint64(key))
	}, bind.Doc("Done reports whether the conversation ended or its owner was removed."))
	bind.Func1(m, "Wait", func(c *bind.Ctx, id int64) completion {
		s := Of(c.World)
		if x := s.lookup(c.Node, id); x != nil && !x.run.Done() {
			if x.completion == 0 {
				x.completion = uint64(x.token)
			}
			return completion(x.completion)
		}
		return 0
	}, bind.Params("run"), bind.Doc("Wait returns a handle for yield. It completes on any ending, failure, cancellation or removal. Read Phase and Result after resuming."))
	bind.Func2(m, "RequestedSequence", func(c *bind.Ctx, run, token int64) asset.Ref[asset.Sequence] {
		x := Of(c.World).lookup(c.Node, run)
		if x == nil || x.token != token {
			return asset.Ref[asset.Sequence]{}
		}
		return asset.NewRef[asset.Sequence](x.run.Sequence())
	}, bind.Params("run", "token"), bind.Doc("RequestedSequence returns the timeline attached to this action, or an empty reference for another owner or an expired token. Pass it to sequence.Prepare before binding roles."))
	bind.Func3(m, "Start", func(c *bind.Ctx, graph asset.Ref[asset.Dialogue], entry string, player int64) int64 {
		if player < 0 || player >= 4 {
			c.Fail("dialogue: expected player 0 to 3")
			return 0
		}
		id, err := Of(c.World).Start(c.Node, graph.ID, entry, int(player))
		if err != nil {
			c.FailErr(err)
		}
		return id
	}, bind.Params("graph", "entry", "player"), bind.Doc("Start runs a named entry for one player and returns its run ID. The calling node owns the conversation."))
	bind.Func4(m, "Transfer", func(c *bind.Ctx, id, token, from, to int64) bool {
		if from < 0 || from >= 4 || to < 0 || to >= 4 {
			return false
		}
		return Of(c.World).Transfer(c.Node, id, token, int(from), int(to))
	}, bind.Params("run", "token", "from", "to"), bind.Doc("Transfer hands a line or choice to another player, refreshes player facts and issues a new token. A stale token or busy destination leaves the conversation unchanged."))
	bind.Func1(m, "VoiceLanguage", func(c *bind.Ctx, id int64) string {
		return Of(c.World).VoiceLanguage(c.Node, id)
	}, bind.Params("run"), bind.Doc("VoiceLanguage returns the language of the take started for this line, or an empty string when no recording started."))
	bind.Func3(m, "RestartVoice", func(c *bind.Ctx, id, token, player int64) bool {
		return Of(c.World).RestartVoice(c.Node, id, token, player)
	}, bind.Params("run", "token", "player"), bind.Doc("RestartVoice stops the current voice and reads this line in the selected language without advancing the dialogue."))
	bind.Func1(m, "Token", func(c *bind.Ctx, id int64) int64 {
		if x := Of(c.World).lookup(c.Node, id); x != nil {
			return x.token
		}
		return 0
	}, bind.Params("run"), bind.Doc("Token returns the presentation token for the current step. Capture it when presenting an answer."))
	for _, q := range []struct {
		name, doc string
		get       func(*session) string
	}{
		{"Phase", "Phase returns line, choice, action, wait, end, failed or cancelled for the current run.", func(x *session) string { return string(x.run.Phase()) }},
		{"Event", "Event returns the event ID on a waiting node or an empty string for a timer.", func(x *session) string { return x.run.Event() }},
		{"Speaker", "Speaker returns the stable speaker ID or an empty string for narration.", func(x *session) string { return x.run.CurrentSpeaker().SpeakerID }},
		{"SpeakerName", "SpeakerName returns the localization key for the speaker's display name.", func(x *session) string { return x.run.CurrentSpeaker().NameKey }},
		{"Text", "Text returns the translation key for the current line.", func(x *session) string { return x.run.Text() }},
		{"Result", "Result returns the author's result ID after an end node.", func(x *session) string { return x.run.Result() }},
	} {
		bind.Func1(m, q.name, func(c *bind.Ctx, id int64) string {
			if x := Of(c.World).lookup(c.Node, id); x != nil {
				return q.get(x)
			}
			return ""
		}, bind.Params("run"), bind.Doc(q.doc))
	}
	bind.Func1(m, "Emotion", func(c *bind.Ctx, id int64) string {
		s := Of(c.World)
		if x := s.lookup(c.Node, id); x != nil {
			face, _ := x.run.SpeakerAt(s.presentationTick(x))
			return face.Emotion
		}
		return ""
	}, bind.Params("run"), bind.Doc("Emotion returns the resolved facial expression, including the neutral fallback."))
	bind.Func1(m, "HistoryCount", func(c *bind.Ctx, id int64) int64 {
		if x := Of(c.World).lookup(c.Node, id); x != nil {
			return int64(x.run.HistoryCount())
		}
		return 0
	}, bind.Params("run"), bind.Doc("HistoryCount returns the number of lines and accepted answers in this conversation, up to 64."))
	for _, q := range []struct{ name, doc string }{
		{"HistoryText", "HistoryText returns the translation key for a line or accepted answer, oldest first. Reading it never advances the conversation."},
		{"HistorySpeaker", "HistorySpeaker returns the speaker name key at a zero-based history index. Answers and narration have no speaker."},
		{"HistoryAnswer", "HistoryAnswer returns the chosen option ID at a zero-based history index. Lines and invalid indices return an empty string."},
	} {
		bind.Func2(m, q.name, func(c *bind.Ctx, id, index int64) string {
			if x := Of(c.World).lookup(c.Node, id); x != nil && index >= 0 && index < int64(x.run.HistoryCount()) {
				t, name, text, _ := x.run.History(int(index))
				switch q.name {
				case "HistorySpeaker":
					return name
				case "HistoryAnswer":
					return t.Answer
				}
				return text
			}
			return ""
		}, bind.Params("run", "index"), bind.Doc(q.doc))
	}
	bind.Func1(m, "Count", func(c *bind.Ctx, id int64) int64 {
		if x := Of(c.World).lookup(c.Node, id); x != nil {
			return int64(x.run.Count())
		}
		return 0
	}, bind.Params("run"), bind.Doc("Count returns how many answers the current choice offers."))
	for _, q := range []struct{ name, doc string }{
		{"ChoiceID", "ChoiceID returns a stable answer ID at a zero-based index, or an empty string."},
		{"ChoiceReason", "ChoiceReason returns the translation key explaining a disabled answer. Enabled answers have an empty key."},
		{"ChoiceText", "ChoiceText returns the answer's translation key at a zero-based index."},
	} {
		bind.Func2(m, q.name, func(c *bind.Ctx, id, index int64) string {
			if x := Of(c.World).lookup(c.Node, id); x != nil && index >= 0 && index < int64(x.run.Count()) {
				opt, _ := x.run.Offer(int(index))
				if q.name == "ChoiceID" {
					return opt.ID
				}
				if q.name == "ChoiceReason" {
					return opt.Reason
				}
				return opt.Text
			}
			return ""
		}, bind.Params("run", "index"), bind.Doc(q.doc))
	}
	bind.Func5(m, "SignalInt", func(c *bind.Ctx, id, token, player int64, event string, value int64) bool {
		return Of(c.World).Deliver(c.Node, id, token, player, event, aetext.Int(value))
	}, bind.Params("run", "token", "player", "event", "value"), bind.Doc("SignalInt delivers one signed integer to a wait with a matching receive field."))
	bind.Func5(m, "SignalText", func(c *bind.Ctx, id, token, player int64, event, value string) bool {
		return Of(c.World).Deliver(c.Node, id, token, player, event, aetext.String(value))
	}, bind.Params("run", "token", "player", "event", "value"), bind.Doc("SignalText delivers a validated string, enum member or stable reference to a waiting node."))
	bind.Func5(m, "SignalBool", func(c *bind.Ctx, id, token, player int64, event string, value bool) bool {
		return Of(c.World).Deliver(c.Node, id, token, player, event, aetext.Bool(value))
	}, bind.Params("run", "token", "player", "event", "value"), bind.Doc("SignalBool delivers a boolean to a wait with a matching receive field."))
	bind.Func5(m, "SignalFloat", func(c *bind.Ctx, id, token, player int64, event string, value float32) bool {
		return Of(c.World).Deliver(c.Node, id, token, player, event, aetext.Float32(value))
	}, bind.Params("run", "token", "player", "event", "value"), bind.Doc("SignalFloat delivers a finite number to a wait with a matching receive field."))
	bind.Func4(m, "Signal", func(c *bind.Ctx, id, token, player int64, event string) bool {
		s := Of(c.World)
		return s.respond(s.lookup(c.Node, id), token, player, "signal", event, false)
	}, bind.Params("run", "token", "player", "event"), bind.Doc("Signal completes a pending wait once if the owner, player, token and event match."))
	bind.Func4(m, "Choose", func(c *bind.Ctx, id, token, player int64, option string) bool {
		return Of(c.World).Choose(c.Node, id, token, player, option)
	}, bind.Params("run", "token", "player", "option"), bind.Doc("Choose accepts an offered ID once from its owner and player. An outdated choice returns false."))
	bind.Func3(m, "Advance", func(c *bind.Ctx, id, token, player int64) bool {
		return Of(c.World).Advance(c.Node, id, token, player)
	}, bind.Params("run", "token", "player"), bind.Doc("Advance confirms the current line once for the player who owns it."))
	bind.Func2(m, "Cancel", func(c *bind.Ctx, id, token int64) bool {
		return Of(c.World).Cancel(c.Node, id, token)
	}, bind.Params("run", "token"), bind.Doc("Cancel closes a live conversation without resolving a pending command."))
	bind.Func3(m, "Resolve", func(c *bind.Ctx, id, token int64, success bool) bool {
		return Of(c.World).Resolve(c.Node, id, token, success)
	}, bind.Params("run", "token", "success"), bind.Doc("Resolve acknowledges one OnDialogueCommand. Failure follows the error port."))
}
