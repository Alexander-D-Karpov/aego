package export

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
)

type audioRouting struct {
	lib      *data.Library
	names    []string
	settings *audio.MixSettings
}

func (r audioRouting) checkScene(sc *scene.Scene, path string, out []problems.Diagnostic) []problems.Diagnostic {
	audio.SceneOutputs(sc, func(h scene.NodeHandle, output string, z *audio.AudioZone2D) {
		if z == nil {
			if slices.Contains(r.names, output) {
				return
			}
		} else if int(z.Bus) < len(audio.Buses) {
			for _, send := range r.settings.Sends {
				if send.To == output && send.From == audio.Buses[z.Bus] && send.Room != "bypass" {
					return
				}
			}
		}
		kind := "output"
		if z != nil {
			kind = "room send"
		}
		out = append(out, diag(CodeScene, problems.Error, fmt.Sprintf("%s: missing audio %s %q on node %q", path, kind, output, sc.Name(h)), path))
	})
	return out
}

func (r audioRouting) checkAsset(res *resolver, e *asset.Entry, out []problems.Diagnostic) []problems.Diagnostic {
	raw, ok := res.blob(e.ID, e.Kind)
	if !ok {
		return append(out, diag(CodeMissing, problems.Error, e.Source+" has no "+string(e.Kind)+" artifact", e.Source))
	}
	var output string
	var err error
	switch e.Kind {
	case asset.ArtData:
		var doc *data.Doc
		doc, err = data.ParseDoc(raw, e.Source)
		if err == nil && doc.Type == audio.NameScore {
			var score *audio.MusicScore
			score, err = data.Get[audio.MusicScore](r.lib, e.ID)
			if err == nil {
				err = score.Check(func(id ids.AssetID) (*asset.AudioArtifact, error) {
					b, ok := res.blob(id, asset.ArtAudio)
					if !ok {
						return nil, fmt.Errorf("missing recording %s", id.Short())
					}
					return asset.DecodeAudio(b)
				}, func(name string) bool { return slices.Contains(r.names, name) })
			}
		} else if err == nil && doc.Type == audio.NameEvent {
			output, err = audio.EventOutput(raw, e.Source)
		}
	case asset.ArtAudio:
		var clip *asset.AudioArtifact
		clip, err = asset.DecodeAudio(raw)
		if err == nil {
			output = clip.Bus
		}
	}
	if err != nil {
		out = append(out, diag(CodeImport, problems.Error, e.Source+": "+firstLine(err.Error()), e.Source))
	} else if output != "" && !slices.Contains(r.names, output) {
		out = append(out, diag(CodeMissing, problems.Error, fmt.Sprintf("%s: missing output bus %q", e.Source, output), e.Source))
	}
	return out
}

func (r *resolver) Data(id ids.AssetID) ([]byte, bool)  { return r.blob(id, asset.ArtData) }
func (r *resolver) Table(id ids.AssetID) ([]byte, bool) { return r.blob(id, asset.ArtTable) }
