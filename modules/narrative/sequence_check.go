package narrative

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/format/sequence"
)

func validateSequence(c *module.AssetCheck) []problems.Diagnostic {
	p, err := sequence.Decode(c.Source, c.Path)
	if err == nil {
		var idx *asset.Index
		if i, ok := c.Data.(interface{ Index() *asset.Index }); ok {
			idx = i.Index()
		}
		src, _ := c.Data.(sequence.Source)
		err = p.CheckAssets(c.ID, src, func(track string, id ids.AssetID) error {
			var kind asset.ArtifactKind
			if idx != nil {
				if e, ok := idx.Lookup(id); ok && !e.Missing && e.Error == "" {
					kind = e.Kind
				}
			}
			var expected asset.ArtifactKind
			switch track {
			case "animClip":
				expected = asset.ArtAnim
			case "sound", "music", "voice":
				expected = asset.ArtAudio
			case "dialogue":
				expected = asset.ArtDialogue
			case "nested":
				expected = asset.ArtSequence
			case "video":
				expected = asset.ArtVideo
			default:
				return fmt.Errorf("unsupported asset on %q track", track)
			}
			if kind != expected {
				return fmt.Errorf("expected %s for %s track, found %q at %s", expected, track, kind, id.String())
			}
			return nil
		})
		if err == nil {
			_, err = LinkSequence(p, c.ID, src)
		}
	}
	if err == nil {
		return nil
	}
	return []problems.Diagnostic{{Code: asset.CodeSequence, Severity: problems.Error, BlocksPlay: true, Subject: problems.Subject{Asset: c.ID, File: c.Path, Kind: problems.SubjectAsset}, Message: err.Error()}}
}
