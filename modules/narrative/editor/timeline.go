package editor

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"sort"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
)

const timelineHandler = narrative.ID + ".timeline"

const firstSequence = `sequence version=1 {
  duration=352800000 fps=30
  role id="Lead" {kind="actor"}
  track id="Pan" {kind="pose" role="Lead" property="x"
    clip id="Approach" {start=0 end=141120000
      key {at=0 value=-1}
      key {at=141120000 value=1}
    }
  }
  marker id="Focus" {at=70560000 kind="signal" target="focus"}
}
`

func registerSequence(r *ext.Registry, audio *audition) error {
	ed := r.Editor()
	session := &shotPreview{ed: ed}
	ed.SequencePreview = session.current
	r.Tick(session.tick)
	registerTakes(r, ed)
	title := i18n.Tr("editor.sequence.new", "Cinematic sequence (.aesequence)…")
	create := func(dir string) error {
		docs, pl := ed.Docs, ed.Pipeline
		if docs == nil || pl == nil || docs.InPlay() || ed.CreateAsset == nil {
			return errors.New(i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		ed.Ask(context.Question{Title: title, Fields: []string{i18n.Tr("editor.art.source_path", "Source path")}, Values: []string{assetops.UniqueFile(ed, dir, "sequence", ".aesequence")}, Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")}, Submit: func(args []string) {
			if len(args) != 1 || ed.Docs != docs || ed.Pipeline != pl || docs.InPlay() || ed.CreateAsset == nil {
				return
			}
			rel := strings.TrimSpace(args[0])
			if path.Ext(rel) != ".aesequence" {
				ed.Notify(context.LevelError, i18n.Tr("editor.sequence.extension", "Choose a path ending in .aesequence."))
				return
			}
			id, err := ed.CreateAsset(rel, []byte(firstSequence))
			if err == nil {
				_, err = ed.OpenAsset(id)
			}
			if err != nil {
				ed.Notify(context.LevelError, err.Error())
			}
		}})
		return nil
	}
	if err := r.CreateAction(context.CreateAction{Key: timelineHandler, Name: title, Category: "Files", Icon: "file.sequence", RunInFolder: create, Run: func(ids.NodeID) error { return create(ed.AssetCreateDirectory("assets")) }}); err != nil {
		return err
	}
	return r.DocumentHandler(document.Handler{
		ID: timelineHandler, Name: i18n.T("editor.sequence.title", "Cinematic sequence"), Icon: "file.sequence", Kinds: []asset.ArtifactKind{asset.ArtSequence}, Extensions: []string{".aesequence"}, TextSource: true,
		Capabilities: document.View | document.EditSource | document.Preview | document.RevealSource | document.EditMetadata,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			d.Source.ExplicitSave = true
			d.Source.ValidateSave = func(data []byte) error { _, err := sequence.Parse(data, d.Path); return err }
			ed.BindSourceJournal(d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				if current, ok := doc.View.(*timeline); ok {
					return current.draw
				}
				v := &timeline{doc: doc, ed: ed, preview: session, audio: audio}
				v.installActions()
				doc.View = v
				doc.RevealElement = v.reveal
				return v.draw
			})(d)
		},
	})
}

type lane struct {
	node  *aetext.Node
	clips []sequence.Clip
	order []int
}

type clipLocation struct{ lane, source int }

// Keep the source order for clipboard, history and overlapping drag previews.
func (v *timeline) visibleClips(index int) []int {
	t := &v.tracks[index]
	first := sort.Search(len(t.order), func(i int) bool {
		return t.clips[t.order[i]].Window.End > v.offset
	})
	seen := v.visible[:0]
	for _, j := range t.order[first:] {
		if t.clips[j].Window.Start >= v.offset+v.span {
			break
		}
		seen = append(seen, j)
	}
	if g := v.drag; g != nil && g.delta != 0 && g.kind != "scrub" && g.kind != "slip" {
		for id := range v.selected {
			if p, ok := v.locations[id]; ok && p.lane == index {
				w := t.clips[p.source].Window
				if w.End <= v.offset || w.Start >= v.offset+v.span {
					seen = append(seen, p.source)
				}
			}
		}
	}
	slices.Sort(seen)
	v.visible = seen
	return seen
}

type timeline struct {
	takes   takeControls
	curve   *keyGraph
	preview *shotPreview
	audio   *audition
	actors  map[string]roleBinding

	doc                            *document.AssetDocument
	ed                             *context.Editor
	rev                            uint64
	links                          storySources
	linkErr                        error
	source                         *aetext.Node
	program                        *sequence.Program
	tracks                         []lane
	locations                      map[string]clipLocation
	visible                        []int
	markers                        []*aetext.Node
	issue, editErr                 error
	active, focus, solo            string
	selected                       map[string]bool
	copies                         []copiedClip
	cursor, offset, span, from, to media.Tick
	grid                           int
	bpm                            uint32
	scroll                         int
	playing, repeat                bool
	start                          float64
	anchor                         media.Tick
	drag                           *clipGesture
	samples                        []sequence.Sample
}

func (v *timeline) refresh() {
	rev := v.doc.Source.Code.Rev()
	sameDocs := rev == v.rev && (v.source != nil || v.issue != nil) && v.links.documentsCurrent(v.ed)
	if sameDocs && (v.ed == nil || v.links.assets == v.ed.AssetRev) {
		return
	}
	v.links.reset(v.ed)
	d, err := sequence.Parse(v.doc.Source.Code.Bytes(), v.doc.Path)
	var linked *sequence.Program
	var linkErr error
	if err == nil {
		linked, linkErr = narrative.LinkSequence(d.Program(), v.doc.Asset, &v.links)
		// An unrelated import advances AssetRev without changing the playback plan.
		if sameDocs && v.program != nil && v.linkErr == nil && linkErr == nil && linked.Revision() == v.program.Revision() {
			return
		}
	}
	v.rev, v.issue, v.linkErr = rev, err, linkErr
	v.playing, v.drag = false, nil
	v.curve = nil
	v.source, v.program, v.tracks, v.markers = nil, nil, nil, nil
	v.samples = nil
	v.locations = nil
	if err != nil {
		return
	}
	v.source, v.program = d.Source(), linked
	if linkErr != nil {
		v.program = d.Program()
	}
	duration := v.program.Duration()
	if v.span <= 0 || v.span > duration {
		v.span = duration
	}
	v.offset = min(v.offset, duration-v.span)
	v.cursor = min(v.cursor, duration)
	if v.to <= v.from || v.to > duration {
		v.from, v.to = 0, duration
	}
	if v.bpm == 0 {
		v.bpm = 120
	}
	v.locations = make(map[string]clipLocation)
	for _, n := range v.source.Blocks {
		switch n.Head {
		case "marker":
			v.markers = append(v.markers, n)
		case "track":
			l := lane{node: n, clips: make([]sequence.Clip, 0, len(n.Blocks)), order: make([]int, 0, len(n.Blocks))}
			for _, b := range n.Blocks {
				c, _ := sequence.ReadClip(b)
				v.locations[c.ID] = clipLocation{len(v.tracks), len(l.clips)}
				l.order = append(l.order, len(l.clips))
				l.clips = append(l.clips, c)
			}
			slices.SortFunc(l.order, func(a, b int) int { return cmp.Compare(l.clips[a].Window.Start, l.clips[b].Window.Start) })
			v.tracks = append(v.tracks, l)
		}
	}
	slices.SortFunc(v.markers, func(a, b *aetext.Node) int {
		if d := cmp.Compare(tickOf(a, "at"), tickOf(b, "at")); d != 0 {
			return d
		}
		return cmp.Compare(tickOf(a, "order"), tickOf(b, "order"))
	})
	for id := range v.selected {
		if _, ok := v.locations[id]; !ok {
			delete(v.selected, id)
		}
	}
	if !v.selected[v.focus] {
		v.focus = ""
	}
	if v.track(v.solo) == nil {
		v.solo = ""
	}
	if v.track(v.active) == nil {
		v.active = ""
		if len(v.tracks) > 0 {
			v.active = attr(v.tracks[0].node)
		}
	}
}

func (v *timeline) track(id string) *lane {
	for i := range v.tracks {
		if attr(v.tracks[i].node) == id {
			return &v.tracks[i]
		}
	}
	return nil
}

func (v *timeline) clip(id string) (*lane, *sequence.Clip) {
	p, ok := v.locations[id]
	if !ok {
		return nil, nil
	}
	t := &v.tracks[p.lane]
	return t, &t.clips[p.source]
}

func tickOf(n *aetext.Node, key string) media.Tick { x, _ := n.Field(key); return media.Tick(x.Int) }
func enabled(n *aetext.Node, key string) bool      { x, _ := n.Field(key); return x.Bool }
func (v *timeline) choose(id string, extend bool) {
	t, c := v.clip(id)
	if c == nil {
		return
	}
	if !extend || v.selected == nil {
		v.selected = map[string]bool{}
	}
	if extend && v.selected[id] {
		delete(v.selected, id)
		v.focus = ""
		return
	}
	v.selected[id] = true
	v.focus, v.active = id, attr(t.node)
}

func (v *timeline) write(rev uint64, apply func(*aetext.Node) error) error {
	if rev != v.rev || v.source == nil || !v.doc.Binding.PreviewCurrent(rev) {
		return errors.New(i18n.Tr("editor.sequence.stale", "The sequence changed. Select the clips again."))
	}
	next := v.source.Clone()
	if err := apply(next); err != nil {
		return err
	}
	return v.doc.Binding.ApplySource(rev, aetext.Write(next))
}
