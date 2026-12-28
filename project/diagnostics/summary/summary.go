package summary

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/project/diagnostics"
)

// Archive owns the exact public payload. The ZIP is built before the user chooses whether to save it.
type Archive struct {
	data    []byte
	archive []byte
}

func (p Archive) Digest() string { return fmt.Sprintf("%x", sha256.Sum256(p.archive)) }
func (p Archive) Text() string   { return string(p.data) }
func (p Archive) Size() int      { return len(p.archive) }

type shareFrame struct{ File, Line, Column int }
type shareSummary struct {
	Version     int
	Engine      string
	Kind        string
	Code        string `json:",omitempty"`
	Partial     bool
	Replay      bool
	Occurrences int
	Frames      []shareFrame `json:",omitempty"`
}

func publicSummary(r diagnostics.CrashReport) shareSummary {
	info := shareSummary{Version: 1, Engine: stats.Version(r.Engine), Partial: r.Partial, Occurrences: max(1, min(r.Repetitions, 128))}
	switch r.Kind {
	case "script", "budget", "panic", "fault", "spike":
		info.Kind = r.Kind
	default:
		info.Kind = "unknown"
	}
	switch r.Code {
	case "AES6001", "AES6002", "AES6003", "AES6004", "AES6005", "AES6006", "AES6007", "AES6008", "AES6009", "AES6010", "SHD009", "MAT004":
		info.Code = r.Code
	}
	files := make(map[string]int)
	for _, fr := range r.Frames[:min(128, len(r.Frames))] {
		if files[fr.Path] == 0 {
			files[fr.Path] = len(files) + 1
		}
		info.Frames = append(info.Frames, shareFrame{files[fr.Path], fr.Line, fr.Column})
	}
	return info
}

func Preview(r diagnostics.CrashReport) (Archive, error) {
	data, err := json.MarshalIndent(publicSummary(r), "", "  ")
	if err != nil {
		return Archive{}, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create("summary.json")
	if err != nil {
		return Archive{}, err
	}
	if _, err = f.Write(data); err != nil {
		return Archive{}, err
	}
	if err = z.Close(); err != nil {
		return Archive{}, err
	}
	return Archive{data: data, archive: b.Bytes()}, nil
}
