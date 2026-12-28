package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/scene/mutate"
)

// InterfaceHost provides snapshots of open screens, language tables and narrative documents on the editor thread.
type InterfaceHost interface {
	InterfaceSource(rel string) (data []byte, version string, open, dirty bool, err error)
	ApplyInterface(rel, version string, source []byte) error
	SaveInterface(rel, version string) error
}

type interfaceSource struct {
	Path     string `json:"path"`
	Asset    string `json:"asset"`
	Origin   string `json:"origin"`
	Revision string `json:"revision"`
	Dirty    bool   `json:"dirty"`
	version  string
	data     []byte
	id       ids.AssetID
}

func (s *Session) interfaceSource(name, ext string) (interfaceSource, error) {
	var v interfaceSource
	id, err := s.asset(name)
	if err != nil {
		return v, err
	}
	rel, ok := s.Pipeline.PathOf(id)
	if !ok || path.Ext(rel) != ext {
		return v, fmt.Errorf("expected an indexed %s document", ext)
	}
	v.Path, v.Asset, v.Origin, v.id = rel, id.String(), "disk", id
	if host, ok := s.host.(InterfaceHost); ok {
		var open bool
		v.data, v.version, open, v.Dirty, err = host.InterfaceSource(rel)
		if err != nil {
			return v, err
		}
		if open {
			v.Origin = "live"
		}
	}
	if v.Origin == "disk" {
		v.data, err = s.read(rel)
		if err != nil {
			return v, err
		}
	}
	if len(v.data) > 16<<20 {
		return v, fmt.Errorf("%s exceeds the 16 MiB editing budget", rel)
	}
	v.Revision = fmt.Sprintf("%s:%s:%x", v.Origin, v.version, sha256.Sum256(v.data))
	return v, nil
}

func (s *Session) editing(a Args, ext string) (interfaceSource, error) {
	v, err := s.interfaceSource(a.Str("file"), ext)
	if err == nil && v.Revision != a.Str("revision") {
		return v, fmt.Errorf("%s changed, expected revision %q, current %q", v.Path, a.Str("revision"), v.Revision)
	}
	return v, err
}

func (s *Session) publishInterface(a Args, v interfaceSource, after []byte, out *Output) (*Output, error) {
	out.DryRun = a.Bool("dry-run")
	if bytes.Equal(v.data, after) {
		out.Changes = nil
		return out, nil
	}
	if v.Origin == "disk" && s.host != nil {
		return nil, fmt.Errorf("open %s in the editor before editing it", v.Path)
	}
	if out.DryRun {
		return out, nil
	}
	var err error
	if v.Origin == "live" {
		err = s.host.(InterfaceHost).ApplyInterface(v.Path, v.version, after)
	} else {
		if err = s.writable(); err == nil {
			out.Files, err = s.save(v.Path, v.data, after)
		}
	}
	if err != nil {
		return nil, err
	}
	next, err := s.interfaceSource(v.Path, path.Ext(v.Path))
	if err != nil {
		return nil, err
	}
	out.Value = next
	return out, nil
}

func (s *Session) saveInterface(a Args) (*Output, error) {
	rel := a.Str("file")
	ext := path.Ext(rel)
	if ext != ".aeui" && ext != ".aeloc" {
		return nil, fmt.Errorf("expected a screen or translation document")
	}
	return s.saveInterfaceDocument(a, ext)
}

func (s *Session) saveInterfaceDocument(a Args, ext string) (*Output, error) {
	rel := a.Str("file")
	v, err := s.editing(a, ext)
	if err != nil {
		return nil, err
	}
	out := &Output{DryRun: a.Bool("dry-run"), Value: v}
	if v.Origin == "disk" {
		out.Notes = []string{"Disk edits are already saved."}
		return out, nil
	}
	out.Changes = []mutate.Change{{Op: "save", Node: v.Asset, Path: v.Path}}
	if !out.DryRun {
		if err = s.host.(InterfaceHost).SaveInterface(rel, v.version); err != nil {
			return nil, err
		}
		out.Value, err = s.interfaceSource(rel, ext)
	}
	return out, err
}

func parseChanges[T any](src string) ([]T, error) {
	var ops []T
	if len(src) > 256<<10 {
		return nil, fmt.Errorf("edit list exceeds 256 KiB")
	}
	dec := json.NewDecoder(strings.NewReader(src))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ops); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || len(ops) == 0 || len(ops) > 128 {
		return nil, fmt.Errorf("expected one array of 1 to 128 edits")
	}
	return ops, nil
}

func interfaceCommands() []*Command {
	fileArg := Arg{Name: "file", Type: "string", Pos: true, Required: true, Doc: "Project path of the .aeui or .aeloc document"}
	editArgs := []Arg{fileArg, {Name: "revision", Type: "string", Required: true, Doc: "Exact revision from ui.get or locale.get"}}
	patchArgs := append(editArgs, Arg{Name: "edits", Type: "string", Required: true, Doc: "JSON array of 1 to 128 changes in execution order"})
	commands := []*Command{
		{Name: "ui.list", Doc: "List indexed screens and language tables with asset IDs and import diagnostics.", Run: (*Session).uiList},
		{Name: "ui.create", Doc: "Create an editable screen from an editor template.", Write: true, Args: []Arg{fileArg, {Name: "template", Type: "string", Doc: "empty, start, hud, pause, volume, confirm, profile or controls"}}, Run: (*Session).uiCreate},
		{Name: "ui.get", Doc: "Inspect a screen source, stable tree, event vocabulary, bindings, origin and revision.", Args: []Arg{fileArg}, Run: (*Session).uiGet},
		{Name: "ui.patch", Doc: "Validate and apply insert, set, move and delete as one edit. Each JSON row uses op, id, parent, position, kind, name and fields (AEGO expressions as strings).", Args: patchArgs, Write: true, Destroys: true, Run: (*Session).uiPatch},
		{Name: "ui.layout", Doc: "Resolve includes, compute hit stack, focus paths and bounds on a logical viewport.", Args: []Arg{fileArg, {Name: "profile", Type: "string", Doc: "JSON with width, height, density, safe, textScale, x, y, reveal, catalog, language, rtl and expansion"}}, Run: (*Session).uiLayout},
		{Name: "ui.save", Doc: "Save an open screen or language table at the given revision. CLI edits on disk are saved on apply.", Args: editArgs, Write: true, Run: (*Session).saveInterface},
		{Name: "locale.get", Doc: "Read languages, messages, translation status, dependencies and revision of a language table.", Args: []Arg{fileArg}, Run: (*Session).localeGet},
		{Name: "locale.patch", Doc: "Edit messages and languages as one operation. Use op add, language, set or rename with key, name, domain, context, language, form, text and state.", Args: patchArgs, Write: true, Run: (*Session).localePatch},
		{Name: "locale.export", Doc: "Export the current table as text, including unsaved changes.", Args: []Arg{fileArg, {Name: "format", Type: "string", Required: true, Doc: "json, csv or po"}, {Name: "language", Type: "string", Doc: "Language for PO"}}, Run: (*Session).localeExport},
		{Name: "locale.import", Doc: "Preview a translation diff with --dry-run or merge reviewed changes.", Write: true, Destroys: true, Args: append(editArgs, Arg{Name: "format", Type: "string", Required: true, Doc: "json, csv or po"}, Arg{Name: "text", Type: "string", Required: true, Doc: "Exchange document contents"}, Arg{Name: "baseline", Type: "string", Doc: "JSON table before translation to detect concurrent edits"}), Run: (*Session).localeImport},
	}
	for _, c := range commands {
		name := c.Name
		icon := "file.screen"
		if strings.HasPrefix(name, "locale.") {
			icon = "file.locales"
		}
		c.Look = Look{Icon: icon, Title: func(a Args) string { return name + " " + file(a) }, Summary: changes}
	}
	return commands
}

func (s *Session) uiList(Args) (*Output, error) {
	var rows []AssetView
	for _, a := range s.Pipeline.Assets() {
		switch path.Ext(a.Path) {
		case ".aeui", ".aeloc":
			rows = append(rows, AssetView{ID: a.ID.String(), Path: a.Path, Kind: string(a.Kind), Error: a.Error})
		}
	}
	return &Output{Value: rows}, nil
}

func (c *Command) ResultSchema() map[string]any {
	str := map[string]any{"type": "string"}
	list := map[string]any{"type": []string{"array", "null"}}
	boolean := map[string]any{"type": "boolean"}
	fields := map[string]any{"asset": str, "path": str, "dirty": boolean, "origin": map[string]any{"enum": []string{"live", "disk"}}, "revision": str}
	var value any = map[string]any{"type": "object", "properties": fields, "required": []string{"asset", "path", "origin", "revision"}}
	switch c.Name {
	case "crash.list":
		value = list
	case "crash.preview":
		value = map[string]any{"type": "object", "required": []string{"id", "digest", "bytes", "summary"}, "properties": map[string]any{"id": str, "digest": str, "bytes": map[string]any{"type": "integer"}, "summary": map[string]any{"type": "object"}}}
	case "script.points":
		value = map[string]any{"type": "object", "required": []string{"generation", "statements"}, "properties": map[string]any{"generation": str, "statements": list, "next": map[string]any{"type": "integer"}}}
	case "script.stack":
		value = map[string]any{"type": "object", "required": []string{"session", "stop", "generation", "reason", "frames"}, "properties": map[string]any{"session": str, "stop": str, "generation": str, "frames": list, "reason": str}}
	case "script.watch":
		value = map[string]any{"type": "object", "required": []string{"stop", "value"}, "properties": map[string]any{"stop": str, "value": str}}
	case "ui.list":
		value = list
	case "story.create", "ui.create":
		value = map[string]any{"type": "object", "properties": map[string]any{"file": str, "source": str}}
	case "ui.get":
		fields["Root"], fields["Source"], fields["Palette"], fields["Elements"] = str, str, list, list
	case "ui.layout":
		fields["Scale"] = map[string]any{"type": "number"}
		fields["Hits"], fields["Issues"], fields["Elements"] = list, list, list
	case "locale.get":
		fields["Table"] = map[string]any{"type": "object"}
		fields["Uses"] = map[string]any{"type": []string{"object", "null"}}
		fields["Missing"], fields["Dynamic"], fields["Status"] = list, list, list
	case "locale.export":
		fields["Text"] = str
	case "locale.import":
		fields["Diff"] = map[string]any{"type": "object"}
	case "story.video":
		fields["origin"] = map[string]any{"const": "prepared"}
		fields["bytes"] = map[string]any{"type": "integer"}
		fields["video"], fields["audio"] = str, str
	case "story.get":
		fields["source"], fields["blocks"], fields["inputs"], fields["active"], fields["keys"] = str, list, map[string]any{"type": "object"}, list, list
	case "story.sheet", "story.recordings":
		fields["catalogRevision"], fields["text"], fields["rows"] = str, str, list
	case "story.route":
		fields["dialogue"], fields["sequence"] = map[string]any{"type": "object"}, map[string]any{"type": "object"}
	case "story.patch", "story.save", "ui.patch", "locale.patch", "ui.save":
	default:
		return nil
	}
	return map[string]any{"type": "object", "required": []string{"ok"}, "properties": map[string]any{"ok": boolean, "dryRun": boolean, "value": value, "changes": list, "problems": list, "files": list, "notes": list}}
}
