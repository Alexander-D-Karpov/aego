package audiosidecar

import (
	"errors"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio/core/edit"
)

func Streamed(s asset.ImportSettings, size int, frames int64, rate int) bool {
	if v, ok := s["stream"]; ok && v.Kind == aetext.VBool {
		return v.Bool
	}
	switch s.String("stream", "auto") {
	case "on", "true":
		return true
	case "off", "false":
		return false
	}
	return size > 2<<20 || float64(frames) > 10*float64(rate)
}

// LoopFrames resolves authoring frames in source space, then rebases them to the playable trim.
func LoopFrames(doc audioedit.Document, settings asset.ImportSettings, decoder any) (int64, int64, error) {
	// Preserve the existing importer precedence when no edit-specific loop is specified, but refuse to silently crop a loop outside the edited range.
	var loopStart, loopEnd int64
	if loop, ok := decoder.(interface{ Loop() (int64, int64, bool) }); ok {
		if start, end, ok := loop.Loop(); ok {
			loopStart, loopEnd = start, end
		}
	}
	if value := settings.Int("loopStart", -1); value >= 0 {
		loopStart = int64(value)
	}
	if value := settings.Int("loopEnd", -1); value >= 0 {
		loopEnd = int64(value)
	}
	if doc.Loop != nil {
		loopStart, loopEnd = doc.Loop.Start, doc.Loop.End
	}
	if loopStart != 0 || loopEnd != 0 {
		if loopStart < doc.Trim.Start || loopEnd > doc.Trim.End || loopStart >= loopEnd {

			return 0, 0, errors.New("loop is outside the edited range")
		}
		loopStart, loopEnd = loopStart-doc.Trim.Start, loopEnd-doc.Trim.Start
	}

	return loopStart, loopEnd, nil
}
