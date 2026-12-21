package editor

import (
	"aego/core/ids"
	"aego/engine/i18n"
	"aego/engine/problems"
	"aego/modules/audio"
)

func (p *plugin) watchMusicProblems() {
	ed := p.ed
	if ed == nil || ed.Problems == nil {
		return
	}
	var rev uint64
	var id ids.AssetID
	var reason string
	ed.Problems.Add(problems.Source{
		Revision: func() uint64 {
			var next audio.MusicStatus
			if w := ed.PlayWorld(); w != nil {
				if s := audio.Of(w); s != nil {
					next = s.InspectMusic()
				}
			}
			if id != next.PrefillFailure || (!id.IsZero() && next.Message != reason) {
				id, reason = next.PrefillFailure, next.Message
				rev++
			}
			return rev
		},
		Append: func(dst []problems.Diagnostic) []problems.Diagnostic {
			if id.IsZero() {
				return dst
			}
			subject := problems.Subject{Kind: problems.SubjectAsset, Asset: id}
			if ed.Pipeline != nil {
				subject.File, _ = ed.Pipeline.PathOf(id)
			}
			return append(dst, problems.Diagnostic{
				Code: audio.CodePrefill, Owner: audio.ID, Subject: subject, Severity: problems.Warning, Message: reason,
				Help: i18n.Tr("i18n.audio.prefill_fix", "Check the incoming section and its clip bundle before requesting another transition."),
			})
		},
	})
}
