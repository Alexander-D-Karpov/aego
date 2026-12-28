package summary

import (
	"encoding/json"

	"go.akarpov.ru/aego/project/diagnostics"
)

type Entry struct {
	ID          string `json:"id"`
	Engine      string `json:"engine"`
	Kind        string `json:"kind"`
	Code        string `json:"code,omitempty"`
	Partial     bool   `json:"partial"`
	Occurrences int    `json:"occurrences"`
	Replay      bool   `json:"replay"`
}

func Catalog(root string) []Entry {
	rows := []Entry{}
	for _, r := range diagnostics.CrashReports(root) {
		s := publicSummary(r)
		rows = append(rows, Entry{ID: r.ID, Engine: s.Engine, Kind: s.Kind, Code: s.Code, Partial: s.Partial, Occurrences: s.Occurrences, Replay: r.Recording != ""})
	}
	return rows
}

type Review struct {
	ID      string          `json:"id"`
	Digest  string          `json:"digest"`
	Bytes   int             `json:"bytes"`
	Summary json.RawMessage `json:"summary"`
}

func (p Archive) Review(id string) Review {
	return Review{ID: id, Digest: p.Digest(), Bytes: p.Size(), Summary: json.RawMessage(p.Text())}
}
