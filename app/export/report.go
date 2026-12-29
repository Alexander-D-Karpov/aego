package export

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

type Issue struct {
	Node     string `json:"node,omitempty"`
	Line     int    `json:"line,omitempty"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	File     string `json:"file,omitempty"`
}

const ReportVersion = 1

type Report struct {
	AppID           string            `json:"appId,omitempty"`
	GameVersion     string            `json:"gameVersion,omitempty"`
	StartScene      string            `json:"startScene,omitempty"`
	CheckedPackages int               `json:"checkedPackages,omitempty"`
	Preflight       *Preflight        `json:"preflight,omitempty"`
	Payload         string            `json:"payloadHash,omitempty"`
	ProjectInputs   string            `json:"projectHash,omitempty"`
	RuntimeInputs   string            `json:"runtimeHash,omitempty"`
	TrimPrefabs     bool              `json:"trimPrefabs,omitempty"`
	PrefabFolders   string            `json:"prefabFolders,omitempty"`
	Prefabs         []PrefabDecision  `json:"prefabs,omitempty"`
	DefaultsHash    string            `json:"defaultsHash,omitempty"`
	DefaultSources  map[string]string `json:"defaultSources,omitempty"`
	SinglePackage   bool              `json:"singlePackage,omitempty"`
	Split           bool              `json:"split,omitempty"`
	PresetID        string            `json:"presetId,omitempty"`
	Stored          bool              `json:"stored,omitempty"`
	MaxBytes        int64             `json:"maxBytes,omitempty"`

	StartMuted  bool                  `json:"startMuted,omitempty"`
	Version     int                   `json:"version"`
	Engine      string                `json:"engine"`
	Output      *Footprint            `json:"outputBytes,omitempty"`
	Comparison  *Comparison           `json:"comparison,omitempty"`
	Inputs      string                `json:"inputHash,omitempty"`
	Published   bool                  `json:"published"`
	Previous    string                `json:"previous,omitempty"`
	Layout      *Composition          `json:"composition,omitempty"`
	Target      string                `json:"target"`
	Profile     string                `json:"profile"`
	Out         string                `json:"out"`
	Binary      string                `json:"binary,omitempty"`
	BinarySize  int64                 `json:"binarySize"`
	BinaryGzip  int64                 `json:"binaryGzip,omitempty"`
	Data        []bundle.Size         `json:"data"`
	DataSize    int64                 `json:"dataSize"`
	Artifacts   int                   `json:"artifacts"`
	Modules     []string              `json:"modules"`
	Millis      int64                 `json:"millis"`
	Hash        string                `json:"hash,omitempty"`
	Blocked     bool                  `json:"blocked"`
	Error       string                `json:"error,omitempty"`
	Issues      []Issue               `json:"issues"`
	Diagnostics []problems.Diagnostic `json:"-"`
}

func severity(s problems.Severity) string {
	switch s {
	case problems.Error:
		return "error"
	case problems.Warning:
		return "warning"
	}
	return "info"
}

func (r *Report) setDiagnostics(ds []problems.Diagnostic) {
	r.Diagnostics = ds
	r.Issues = make([]Issue, 0, len(ds))
	for _, d := range ds {
		issue := Issue{Code: d.Code, Severity: severity(d.Severity), Message: d.Message, File: d.Subject.File, Line: d.Subject.Line}
		if !d.Subject.Node.IsZero() {
			issue.Node = d.Subject.Node.String()
		}
		r.Issues = append(r.Issues, issue)
	}
	r.Blocked = Blocking(ds) > 0
}

func Bytes(n int64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + " KB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

func (r *Report) Lines() [][2]string {
	out := [][2]string{{i18n.Tr("editor.export.target", "Target"), r.Target}, {i18n.Tr("editor.export.profile", "Profile"), r.Profile}}
	if r.AppID != "" {
		out = append(out, [2]string{i18n.Tr("editor.export.application", "Application"), r.AppID + " · " + r.GameVersion})
	}
	if p := r.Preflight; p != nil {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.application", "Application"), i18n.Tr("editor.export.summary.only", "Check only")}, [2]string{i18n.Tr("editor.export.summary.prepared", "Prepared resources"), Bytes(p.PreparedBytes)})
		if r.Profile == project.BuildMobile {
			out = append(out, [2]string{i18n.Tr("editor.export.summary.scale", "Render scale"), strconv.FormatFloat(p.RenderScale, 'f', -1, 64)},
				[2]string{i18n.Tr("editor.export.summary.ui_scale", "UI scale"), strconv.FormatFloat(p.UIScale, 'f', -1, 64)},
				[2]string{i18n.Tr("editor.export.summary.documents", "UI documents"), strconv.Itoa(p.UIDocuments)}, [2]string{i18n.Tr("editor.export.summary.touch", "Direct touch"), strconv.FormatBool(p.DirectTouch)},
				[2]string{i18n.Tr("editor.export.summary.actions", "Input actions"), strconv.Itoa(p.InputActions)})
			for _, v := range p.Screens {
				label := fmt.Sprintf("%d×%d", v.Width, v.Height)
				out = append(out, [2]string{i18n.Tr("editor.export.summary.controls", "Controls") + " " + label, strconv.Itoa(v.Controls)})
				if v.MinSide > 0 {
					out = append(out, [2]string{i18n.Tr("editor.export.summary.side", "Smallest side") + " " + label, strconv.Itoa(v.MinSide) + " px · " + v.Source})
				}
			}
		}
	} else {
		out = append(out, [2]string{"Output", r.Out})
	}
	if r.TrimPrefabs || r.PrefabFolders != "" {
		for _, p := range r.Prefabs {
			if p.Excluded {
				out = append(out, [2]string{"Excluded " + p.Source, Bytes(p.Prepared)})
			}
		}
	}
	if r.PresetID != "" {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.preset", "Preset"), r.PresetID})
	}
	if r.MaxBytes > 0 {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.limit", "Output limit"), Bytes(r.MaxBytes)})
	}
	if r.Previous != "" {
		out = append(out, [2]string{"Previous output", r.Previous})
	}
	if r.CheckedPackages > 0 {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.packages_checked", "Runtime packages checked"), strconv.Itoa(r.CheckedPackages)})
	}
	if r.Binary != "" {
		s := r.Binary + " (" + Bytes(r.BinarySize)
		if r.BinaryGzip > 0 {
			s += ", gzip " + Bytes(r.BinaryGzip)
		}
		out = append(out, [2]string{"Binary", s + ")"})
	}
	if r.Artifacts > 0 {
		out = append(out, [2]string{"Data", Bytes(r.DataSize) + " in " + strconv.Itoa(r.Artifacts) + " artifacts"})
		for _, s := range r.Data {
			out = append(out, [2]string{"  " + s.Kind, Bytes(s.Bytes) + ", " + strconv.Itoa(s.Count)})
		}
	}
	if r.Output != nil {
		out = append(out, [2]string{"Support files", Bytes(r.Output.Other)}, [2]string{"On disk", Bytes(r.Output.Total)})
	}
	if r.Comparison != nil {
		if len(r.Comparison.Settings) > 0 {
			out = append(out, [2]string{"Changed settings", strings.Join(r.Comparison.Settings, ", ")})
		}
		out = append(out, [2]string{"Size change", fmt.Sprintf("%+d B", r.Comparison.Bytes)},
			[2]string{i18n.Tr("editor.export.summary.initial", "Startup payload change"), fmt.Sprintf("%+d B", r.Comparison.Initial)},
			[2]string{i18n.Tr("editor.export.summary.new_blocks", "New block bytes"), Bytes(r.Comparison.NewPayload)})
		for _, c := range r.Comparison.Changes {
			out = append(out, [2]string{c.Path, strings.Join(c.Changes, ", ")})
		}
	}
	if len(r.Modules) > 0 {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.modules", "Modules"), strings.Join(r.Modules, ", ")})
	}
	if r.Millis > 0 {
		out = append(out, [2]string{i18n.Tr("editor.export.summary.time", "Time"), strconv.FormatFloat(float64(r.Millis)/1000, 'f', 1, 64) + " s"})
	}
	if len(r.Hash) >= 16 {
		out = append(out, [2]string{"Content hash", r.Hash[:16]})
	}
	return out
}

func (r *Report) Print(w io.Writer) {
	for _, is := range r.Issues {
		file := is.File
		if is.Line > 0 {
			file += ":" + strconv.Itoa(is.Line)
		}
		if file == "" {
			file = "export"
		}
		fmt.Fprintf(w, "%s: %s %s: %s\n", file, is.Severity, is.Code, is.Message)
	}
	if r.Blocked && r.Preflight == nil {
		fmt.Fprintf(w, "export: blocked by %d problem(s)\n", Blocking(r.Diagnostics))
		return
	}
	if r.Preflight == nil && (r.Error != "" || (r.Binary == "" && !r.TrimPrefabs && r.PrefabFolders == "")) {
		return
	}
	width := 0
	lines := r.Lines()
	for _, l := range lines {
		width = max(width, len(l[0]))
	}
	for _, l := range lines {
		fmt.Fprintf(w, "%-*s  %s\n", width, l[0], l[1])
	}
}

func (r *Report) JSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
