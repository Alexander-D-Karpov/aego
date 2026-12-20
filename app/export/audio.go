package export

import (
	"fmt"
	"slices"

	"aego/asset"
	"aego/engine/problems"
	"aego/modules/audio"
	"aego/scene"
)

type audioRouting struct {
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
		output, err = audio.EventOutput(raw, e.Source)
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
