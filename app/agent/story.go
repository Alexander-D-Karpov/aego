package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
)

const storyGraph = ".aedialogue"
const storyScore = ".aesequence"

func storyExt(ext string) bool { return ext == storyGraph || ext == storyScore }

func storyCommands() []*Command {
	src := Arg{Name: "file", Type: "string", Pos: true, Required: true, Doc: "Project path of the .aedialogue or .aesequence source"}
	rev := Arg{Name: "revision", Type: "string", Required: true, Doc: "Exact revision returned by story.get"}
	arg := func(k, desc string) Arg { return Arg{Name: k, Type: "string", Required: true, Doc: desc} }
	commands := []*Command{
		{Name: "story.get", Doc: "Read the live or disk story, dirty flag, revision, IDs, fields and translation uses. Sample active clips at an absolute sequence tick.", Args: []Arg{src, {Name: "at", Type: "string", Doc: "Sequence tick in decimal"}, {Name: "find", Type: "string", Doc: "Find matching blocks by ID, label or field text"}}, Run: (*Session).storyGet},
		{Name: "story.route", Doc: "Rehearse in isolation. Dialogue uses entry, player, globals, parameters, steps, budget, catalog and language. Sequence compares normal playback with Skip using answers, ready, globals, expect and skipAt.", Args: []Arg{src, arg("route", "JSON route. Supply values as Aego text literals and times as decimal strings.")}, Run: (*Session).storyRoute},
		{Name: "story.create", Doc: "Create a new dialogue or sequence under assets from a complete Aego text source.", Args: []Arg{src, arg("source", "New document text")}, Write: true, Run: (*Session).storyCreate},
		{Name: "story.patch", Doc: "Edit by stable ID. JSON operations insert, set, remove, move, split, shift cues by delta, or activate a take by language. The whole batch is validated before publication. Use dry-run to preview.", Args: []Arg{src, rev, arg("edits", "Array of op, id, parent, source, field, value, delta, at, newId as applicable. Times and field literals are strings.")}, Write: true, Destroys: true, Run: (*Session).storyPatch},
		{Name: "story.save", Doc: "Save a live dialogue or sequence at its exact revision. Disk changes are already saved.", Args: []Arg{src, rev}, Write: true, Run: (*Session).storySave},
	}
	catalog := arg("catalog", "Project path of the .aeloc table")
	format := arg("format", "csv or json")
	commands = append(commands,
		&Command{Name: "story.video", Doc: "Check imported Matroska tracks, trim, poster, seek table and storage limits. Optional budget in bytes and full frame-header scan.", Args: []Arg{{Name: "file", Type: "string", Required: true, Pos: true, Doc: "Project path of an indexed .mkv"}, {Name: "budget", Type: "integer", Doc: "Maximum combined size of the prepared clip in bytes"}, {Name: "scan", Type: "boolean", Doc: "Read all frame headers for clips up to 16 MiB"}}, Run: (*Session).storyVideo},
		&Command{Name: "story.sheet", Doc: "Export localized recording assignments with text revisions and stable line IDs.", Args: []Arg{src, catalog, format}, Run: (*Session).storySheet},
		&Command{Name: "story.recordings", Doc: "Review or import a returned recording sheet against indexed audio. Dry-run lists stale rows, conflicts and missing takes.", Args: []Arg{src, rev, catalog, arg("catalogRevision", "Exact translation revision from story.sheet"), format, arg("text", "Returned recording sheet"), arg("folder", "Indexed project audio folder")}, Write: true, Run: (*Session).storyRecordings})
	for _, c := range commands {
		name := c.Name
		icon := "file.dialogue"
		switch name {
		case "story.route":
			icon = "cue.branch"
		case "story.video":
			icon = "file.video"
		case "story.sheet":
			icon = "file.export"
		case "story.recordings":
			icon = "mixer.voice"
		case "story.save":
			icon = "file.save"
		case "story.patch":
			icon = "tool.pencil"
		}
		c.Look = Look{Icon: icon, Title: func(a Args) string { return name + " " + file(a) }, Summary: changes}
	}
	return commands
}

func storyExtension(a Args) (string, error) {
	ext := path.Ext(a.Str("file"))
	if !storyExt(ext) {
		return "", fmt.Errorf("expected a dialogue or a sequence path")
	}
	return ext, nil
}

type storySources struct {
	sources
	session   *Session
	err       error
	remaining int
}

func (r *storySources) Dialogue(id ids.AssetID) ([]byte, bool) {
	if r.err != nil {
		return nil, false
	}
	v, err := r.session.interfaceSource(id.String(), storyGraph)
	if err == nil {
		r.remaining -= len(v.data)
		if r.remaining < 0 {
			err = fmt.Errorf("linked story input budget exceeded")
		}
	}
	if err == nil {
		var d *dialogue.Document
		d, err = dialogue.Parse(v.data, v.Path)
		if err == nil {
			return d.Binary(), true
		}
	}
	r.err = err
	return nil, false
}

func (s *Session) checkDialogue(v interfaceSource, doc *dialogue.Document) error {
	src := &storySources{sources: sources{s.Pipeline}, session: s, remaining: 2 * sequence.MaxSource}
	err := narrative.CheckDialogueLinks(doc.Graph(), v.id, src)
	if src.err != nil {
		return src.err
	}
	return err
}

// Nested previews must resolve unsaved child sequences before falling back to disk.
func (r *storySources) Sequence(id ids.AssetID) ([]byte, bool) {
	if r.err != nil {
		return nil, false
	}
	v, err := r.session.interfaceSource(id.String(), storyScore)
	if err == nil {
		r.remaining -= len(v.data)
		if r.remaining < 0 {
			err = fmt.Errorf("nested sequence input budget exceeded")
		}
	}
	if err == nil {
		var d *sequence.Document
		d, err = sequence.Parse(v.data, v.Path)
		if err == nil {
			return d.Binary(), true
		}
	}
	r.err = err
	return nil, false
}

func (s *Session) linkStory(v interfaceSource, doc *sequence.Document) (*sequence.Program, error) {
	src := &storySources{sources: sources{s.Pipeline}, session: s, remaining: 2 * sequence.MaxSource}
	p, err := narrative.LinkSequence(doc.Program(), v.id, src)
	if src.err != nil {
		return nil, src.err
	}
	return p, err
}

type storyBlock struct {
	ID, Parent, Kind, Label string
	Fields                  map[string]string
}
type storyKey struct{ ID, Field, Key string }
type storyInfo struct {
	interfaceSource
	Source   string               `json:"source"`
	Blocks   []storyBlock         `json:"blocks"`
	Keys     []storyKey           `json:"keys,omitempty"`
	Inputs   *sequence.TakeInputs `json:"inputs,omitempty"`
	Active   []sequence.Sample    `json:"active,omitempty"`
	Duration string               `json:"duration,omitempty"`
}

func storyID(n *aetext.Node) string { v, _ := n.Attr("id"); return v.Str }

func (s *Session) storyGet(a Args) (*Output, error) {
	ext, err := storyExtension(a)
	if err != nil {
		return nil, err
	}
	v, err := s.interfaceSource(a.Str("file"), ext)
	if err != nil {
		return nil, err
	}
	out := storyInfo{interfaceSource: v, Source: string(v.data)}
	var root *aetext.Node
	if ext == storyGraph {
		if a.Has("at") {
			return nil, fmt.Errorf("at requires a sequence")
		}
		d, err := dialogue.Parse(v.data, v.Path)
		if err != nil {
			return nil, err
		}
		if err = s.checkDialogue(v, d); err != nil {
			return nil, err
		}
		d.VisitKeys(func(id, field, key string) { out.Keys = append(out.Keys, storyKey{id, field, key}) })
		root = d.Source()
	} else {
		d, err := sequence.Parse(v.data, v.Path)
		if err != nil {
			return nil, err
		}
		root = d.Source()
		p, err := s.linkStory(v, d)
		if err != nil {
			return nil, err
		}
		ins := p.TakeInputs()
		out.Inputs = &ins
		out.Duration = strconv.FormatInt(int64(p.Duration()), 10)
		if a.Has("at") {
			at, err := storyTick(a.Str("at"))
			if err != nil || at < 0 || at > p.Duration() {
				return nil, fmt.Errorf("invalid sequence position")
			}
			out.Active = p.Evaluate(nil, at)
		}
	}
	find := strings.ToLower(a.Str("find"))
	var walk func(*aetext.Node, string)
	walk = func(n *aetext.Node, parent string) {
		id := storyID(n)
		if find == "" || strings.Contains(strings.ToLower(n.Head+" "+id+" "+n.Label), find) || fieldMatch(n.Fields, find) {
			out.Blocks = append(out.Blocks, storyBlock{id, parent, n.Head, n.Label, values(n.Fields)})
		}
		for _, child := range n.Blocks {
			walk(child, id)
		}
	}
	walk(root, "")
	return &Output{Value: out}, nil
}

func fieldMatch(fields []aetext.Field, find string) bool {
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f.Name+" "+aetext.FormatValue(f.Value)), find) {
			return true
		}
	}
	return false
}

func storyTick(raw string) (media.Tick, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	return media.Tick(v), err
}

func storyLiteral(s string) (aetext.Value, error) {
	n, err := aetext.ParseLimited([]byte("row { field="+s+"\n}"), "value", aetext.Limits{MaxDepth: 10, MaxItems: 32768})
	if err != nil {
		return aetext.Value{}, err
	}
	if len(n.Fields) != 1 || len(n.Blocks) != 0 {
		return aetext.Value{}, fmt.Errorf("expected one Aego value")
	}
	return n.Fields[0].Value, nil
}

func (s *Session) storySave(a Args) (*Output, error) {
	ext, err := storyExtension(a)
	if err != nil {
		return nil, err
	}
	return s.saveInterfaceDocument(a, ext)
}

func (s *Session) storyCreate(a Args) (*Output, error) {
	ext, err := storyExtension(a)
	if err != nil {
		return nil, err
	}
	data := []byte(a.Str("source"))
	if ext == storyGraph {
		if _, err := dialogue.Parse(data, a.Str("file")); err != nil {
			return nil, err
		}
	} else if _, err := sequence.Parse(data, a.Str("file")); err != nil {
		return nil, err
	}
	return s.createMaterialSource(a, ext, data)
}

func readStoryRoute(raw string, dst any) error {
	if len(raw) > 256<<10 {
		return fmt.Errorf("route exceeds 256 KiB")
	}
	d := json.NewDecoder(bytes.NewBufferString(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("expected one route object")
	}
	return nil
}
