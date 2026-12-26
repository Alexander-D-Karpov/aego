package editor

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
)

func optionalText(b *aetext.Node, key, text string) {
	if text == "" {
		b.RemoveField(key)
	} else {
		b.SetField(key, aetext.String(text))
	}
}

type sequenceForm struct {
	context.Question
}

func (q *sequenceForm) add(label string, value any, choices ...string) {
	q.Fields = append(q.Fields, label)
	q.Values = append(q.Values, fmt.Sprint(value))
	q.Choices = append(q.Choices, choices)
}

func (v *timeline) prompt(q sequenceForm, submit func([]string) error) {
	rev := v.rev
	q.Buttons = applyButtons()
	q.Submit = func(args []string) {
		if len(args) != len(q.Fields) || v.rev != rev || !v.doc.Binding.PreviewCurrent(rev) {
			v.editErr = sequence.ErrOutside
			return
		}
		for i := range args {
			args[i] = strings.TrimSpace(args[i])
		}
		v.editErr = submit(args)
	}
	v.ed.Ask(q.Question)
}

func parseTicks(values []string) ([]media.Tick, error) {
	result := make([]media.Tick, len(values))
	for i, text := range values {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, err
		}
		result[i] = media.Tick(n)
	}
	return result, nil
}

func readRate(text string) (media.Rate, error) {
	num, den, found := strings.Cut(text, "/")
	if !found {
		den = "1"
	}
	p, err := strconv.ParseUint(num, 10, 32)
	if err != nil {
		return media.Rate{}, err
	}
	q, err := strconv.ParseUint(den, 10, 32)
	if err != nil {
		return media.Rate{}, err
	}
	if p == 0 || q == 0 {
		return media.Rate{}, sequence.ErrWindow
	}
	return media.Rate{Num: uint32(p), Den: uint32(q)}, nil
}

func (v *timeline) editRange() {
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.range_title", "Preview range · 70,560,000 ticks per second")
	q.add(i18n.Tr("editor.sequence.cursor", "Cursor"), v.cursor)
	q.add(i18n.Tr("editor.sequence.start", "Start"), v.from)
	q.add(i18n.Tr("editor.sequence.end", "End"), v.to)
	q.add("BPM", v.bpm)
	loop := []string{i18n.Tr("editor.sequence.once", "Once"), i18n.Tr("editor.sequence.repeat", "Loop")}
	q.add(i18n.Tr("editor.sequence.play", "Play"), loop[map[bool]int{true: 1}[v.repeat]], loop...)
	q.add(i18n.Tr("editor.sequence.duration", "Sequence length"), v.program.Duration())
	rate := v.program.Rate()
	q.add("FPS (p/q)", fmt.Sprintf("%d/%d", rate.Num, rate.Den))
	playback := "game"
	if v.program.Unscaled() {
		playback = "unscaled"
	}
	q.add(i18n.Tr("editor.sequence.clock", "Playback clock"), playback, "game", "unscaled")
	v.prompt(q, func(s []string) error {
		values, err := parseTicks(s[:4])
		if err != nil {
			return err
		}
		at, from, to, bpm := values[0], values[1], values[2], values[3]
		length, err := strconv.ParseInt(s[5], 10, 64)
		if err != nil {
			return err
		}
		duration := media.Tick(length)
		next, err := readRate(s[6])
		if err != nil {
			return err
		}
		if to == v.program.Duration() {
			to = duration
		}
		if from < 0 || from >= to || to > duration || at < 0 || at > duration || bpm < 1 || bpm > 999 {
			return sequence.ErrWindow
		}
		if duration != v.program.Duration() || rate != next || playback != s[7] {
			if err := v.write(v.rev, func(root *aetext.Node) error {
				if playback != s[7] {
					if s[7] == "game" {
						root.RemoveField("clock")
					} else {
						root.SetField("clock", aetext.String(s[7]))
					}
				}
				root.SetField("duration", aetext.Int(length))
				root.SetField("fps", aetext.Int(int64(next.Num)))
				root.SetField("den", aetext.Int(int64(next.Den)))
				return nil
			}); err != nil {
				return err
			}
			v.refresh()
			if v.issue != nil {
				return v.issue
			}
		}
		v.seek(at)
		v.from, v.to, v.bpm, v.repeat = from, to, uint32(bpm), s[4] == loop[1]
		return nil
	})
}

func findTimelineNode(root *aetext.Node, id string) *aetext.Node {
	for _, n := range root.Blocks {
		if attr(n) == id {
			return n
		}
	}
	return nil
}

func (v *timeline) newTrack() {
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.add_track", "Add track and bind a role")
	q.add("ID", fmt.Sprintf("Track%d", len(v.tracks)+1))
	q.add(i18n.Tr("editor.sequence.type", "Type"), "pose", "pose", "shot", "property", "animClip", "music", "sound", "voice", "subtitle", "overlay", "dialogue", "nested", "video")
	q.add(i18n.Tr("editor.sequence.role", "Role"), "Lead")
	q.add(i18n.Tr("editor.sequence.property", "Property"), "x")
	v.prompt(q, func(s []string) error {
		err := v.write(v.rev, func(root *aetext.Node) error {
			if findTimelineNode(root, s[2]) == nil {
				n := &aetext.Node{Head: "role", Attrs: identity(s[2])}
				n.SetField("kind", aetext.String(sequence.RoleKind(s[1])))
				root.Blocks = append(root.Blocks, n)
			}
			n := &aetext.Node{Head: "track", Attrs: identity(s[0])}
			n.SetField("kind", aetext.String(s[1]))
			n.SetField("role", aetext.String(s[2]))
			n.SetField("property", aetext.String(s[3]))
			root.Blocks = append(root.Blocks, n)
			return nil
		})
		if err == nil {
			v.active = s[0]
			v.scroll = len(v.tracks)
			v.selected, v.focus = nil, ""
		}
		return err
	})
}

func (v *timeline) trackDialog() {
	lane := v.track(v.active)
	if lane == nil {
		v.newTrack()
		return
	}
	n := lane.node
	var q sequenceForm
	q.Title = attr(n) + " · " + stringValue(n, "kind")
	var roles []string
	for _, r := range v.program.Roles() {
		if r.Kind == sequence.RoleKind(stringValue(n, "kind")) {
			roles = append(roles, r.ID)
		}
	}
	q.add(i18n.Tr("editor.sequence.role", "Role"), stringValue(n, "role"), roles...)
	q.add(i18n.Tr("editor.sequence.property", "Property"), stringValue(n, "property"))
	q.add(i18n.Tr("editor.sequence.priority", "Priority"), tickOf(n, "priority"))
	q.add(i18n.Tr("editor.sequence.group", "Group"), stringValue(n, "group"))
	v.prompt(q, func(s []string) error {
		priority, err := strconv.ParseInt(s[2], 10, 16)
		if err != nil {
			return err
		}
		return v.write(v.rev, func(root *aetext.Node) error {
			b := findTimelineNode(root, attr(n))
			if err := requireEditable(b); err != nil {
				return err
			}
			b.SetField("role", aetext.String(s[0]))
			b.SetField("property", aetext.String(s[1]))
			b.SetField("priority", aetext.Int(priority))
			optionalText(b, "group", s[3])
			return nil
		})
	})
}

func laneAsset(kind string) asset.ArtifactKind {
	switch kind {
	case "music", "sound", "voice":
		return asset.ArtAudio
	case "nested":
		return asset.ArtSequence
	case "animClip":
		return asset.ArtAnim
	case "dialogue":
		return asset.ArtDialogue
	case "video":
		return asset.ArtVideo
	}
	return ""
}

func (v *timeline) itemDrop(f *services.Frame, l *lane, area mathx.Rect) {
	p, ok := f.DnD.Target(f.UI, area, context.KindAsset)
	if !ok {
		return
	}
	a, ok := p.Data.(context.AssetPayload)
	if !ok || a.Kind != laneAsset(stringValue(l.node, "kind")) || a.ID == v.doc.Asset {
		v.editErr = errors.New(i18n.Tr("editor.sequence.bad_asset", "Choose an asset compatible with this track."))
		return
	}
	v.active = attr(l.node)
	v.seek(v.snap(v.point(area, f.UI.Mouse().X), 0, false))
	v.clipForm(l, nil, a.ID)
}

func (v *timeline) clipDialog(add bool) {
	l, c := v.clip(v.focus)
	if add {
		l, c = v.track(v.active), nil
	}
	if l == nil {
		v.editErr = sequence.ErrOutside
		return
	}
	v.clipForm(l, c, ids.AssetID{})
}

func (v *timeline) clipForm(l *lane, c *sequence.Clip, assetID ids.AssetID) {
	if err := requireEditable(l.node); err != nil {
		v.editErr = err
		return
	}
	kind := stringValue(l.node, "kind")
	need := laneAsset(kind)
	add := c == nil
	if add {
		end := v.program.Duration()
		if end-v.cursor > media.Second {
			end = v.cursor + media.Second
		}
		c = &sequence.Clip{ID: "Clip_" + fresh()[:8], Window: sequence.Window{Start: v.cursor, End: end, Speed: media.Rate{Num: 1, Den: 1}}, Asset: assetID}
	}
	w := c.Window
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.clip_ticks", "Clip · ticks") + " · " + attr(l.node)
	q.add("ID", c.ID)
	q.add(i18n.Tr("editor.sequence.start", "Start"), w.Start)
	q.add(i18n.Tr("editor.sequence.end", "End"), w.End)
	q.add(i18n.Tr("editor.sequence.source", "Source in"), w.In)
	q.add(i18n.Tr("editor.sequence.rate", "Speed (p/q)"), fmt.Sprintf("%d/%d", w.Speed.Num, w.Speed.Den))
	q.add(i18n.Tr("editor.sequence.fade_in", "Fade in"), c.FadeIn)
	q.add(i18n.Tr("editor.sequence.fade_out", "Fade out"), c.FadeOut)
	objects := map[string]ids.AssetID{}
	if need != "" {
		var paths []string
		current := ""
		if v.ed.Pipeline != nil {
			for _, a := range v.ed.Pipeline.Assets() {
				if a.Kind != need || a.ID == v.doc.Asset || a.Error != "" {
					continue
				}
				paths = append(paths, a.Path)
				objects[a.Path] = a.ID
				if a.ID == c.Asset {
					current = a.Path
				}
			}
		}
		slices.Sort(paths)
		if current == "" && c.Asset.IsZero() && len(paths) > 0 {
			current = paths[0]
		}
		q.add(i18n.Tr("editor.sequence.asset", "Asset"), current, paths...)
		if kind == "video" {
			q.add(i18n.Tr("editor.sequence.mute_video", "Mute embedded audio"), c.MuteVideo, "false", "true")
		}
		if need == asset.ArtAudio {
			q.add(i18n.Tr("editor.sequence.bus", "Mixer bus ID (blank for default)"), c.Mix.Bus)
			q.add(i18n.Tr("editor.sequence.pan", "Pan (−1 to 1)"), c.Mix.Pan)
			q.add(i18n.Tr("editor.sequence.spatial", "Follow bound node in space"), c.Mix.Spatial, "false", "true")
		}
		if kind == "animClip" {
			events := c.Events
			if events == "" {
				events = "off"
			}
			q.add(i18n.Tr("editor.sequence.anim_events", "Forward animation events"), events, "off", "gameplay", "presentation", "all")
		}
		if kind == "nested" {
			var pairs []string
			for _, m := range c.Bindings {
				pairs = append(pairs, m.Child+"="+m.Parent)
			}
			q.add(i18n.Tr("editor.sequence.roles", "Child=Parent, …"), strings.Join(pairs, ", "))
		}
	} else if kind == "subtitle" {
		q.add(i18n.Tr("editor.sequence.caption", "Caption key"), c.Key)
	}
	v.prompt(q, func(s []string) error {
		times, err := parseTicks(s[1:4])
		if err != nil {
			return err
		}
		fades, err := parseTicks(s[5:7])
		if err != nil {
			return err
		}
		rate, err := readRate(s[4])
		if err != nil {
			return err
		}
		next := w
		next.Start, next.End, next.In = times[0], times[1], times[2]
		next.Speed = rate
		if next.Speed != w.Speed {
			next.Phase = 0
		}
		err = v.write(v.rev, func(root *aetext.Node) error {
			t := findTimelineNode(root, attr(l.node))
			b := findTimelineNode(t, c.ID)
			if add {
				b = &aetext.Node{Head: "clip"}
				t.Blocks = append(t.Blocks, b)
				if kind == "property" || kind == "pose" || kind == "overlay" {
					k := &aetext.Node{Head: "key"}
					k.SetField("at", aetext.Int(int64(next.In)))
					k.SetField("value", aetext.Int(0))
					b.Blocks = append(b.Blocks, k)
				}
			}
			b.Attrs = identity(s[0])
			sequence.WriteWindow(b, next)
			b.SetField("fadeIn", aetext.Int(int64(fades[0])))
			b.SetField("fadeOut", aetext.Int(int64(fades[1])))
			if need != "" {
				id, ok := objects[s[7]]
				if !ok {
					return errors.New(i18n.Tr("editor.sequence.bad_asset", "Choose an asset compatible with this track."))
				}
				b.SetField("asset", aetext.AssetRef(id.String()))
				if kind == "video" {
					mute, err := strconv.ParseBool(s[8])
					if err != nil {
						return err
					}
					b.SetField("muteVideo", aetext.Bool(mute))
				}
				if need == asset.ArtAudio {
					pan, err := strconv.ParseFloat(s[9], 32)
					if err != nil {
						return err
					}
					if !(pan >= -1 && pan <= 1) {
						return sequence.ErrWindow
					}
					spatial, err := strconv.ParseBool(s[10])
					if err != nil {
						return err
					}
					optionalText(b, "bus", s[8])
					b.SetField("pan", aetext.Float32(float32(pan)))
					b.SetField("spatial", aetext.Bool(spatial))
				}
				if kind == "animClip" {
					events := s[8]
					if events == "off" {
						events = ""
					}
					optionalText(b, "events", events)
				}
				if kind == "nested" {
					b.RemoveField("roles")
					if s[8] != "" {
						var mappings []aetext.Value
						for _, pair := range strings.Split(s[8], ",") {
							child, parent, ok := strings.Cut(pair, "=")
							if !ok {
								return errors.New(i18n.Tr("editor.sequence.roles", "Child=Parent, …"))
							}
							mappings = append(mappings, aetext.Struct(aetext.Field{Name: "child", Value: aetext.String(strings.TrimSpace(child))}, aetext.Field{Name: "parent", Value: aetext.String(strings.TrimSpace(parent))}))
						}
						b.SetField("roles", aetext.List(mappings...))
					}
				}
			} else if kind == "subtitle" {
				b.SetField("text", aetext.String(s[7]))
			}
			return nil
		})
		if err == nil {
			v.selected = map[string]bool{s[0]: true}
			v.focus = s[0]
		}
		return err
	})
}

func (v *timeline) keyDialog() {
	l, c := v.clip(v.focus)
	if c == nil {
		v.editErr = sequence.ErrOutside
		return
	}
	pos, err := c.Window.Sample(v.cursor)
	if err != nil {
		v.editErr = err
		return
	}
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.key", "Key") + " · " + c.ID
	var choices []string
	for i := curve.None; i < curve.EasingCount; i++ {
		choices = append(choices, i.String())
	}
	k := sequence.Key{At: pos, Ease: curve.Linear}
	for _, key := range c.Keys {
		if key.At == pos {
			k = key
			break
		}
	}
	q.add(i18n.Tr("editor.sequence.source_tick", "Source tick"), pos)
	q.add(i18n.Tr("editor.sequence.value", "Value"), k.Value)
	name := k.Ease.String()
	if k.Bezier {
		name = "bezier"
	}
	q.add(i18n.Tr("editor.sequence.ease", "Interpolation"), name, append(choices, "bezier")...)
	v.prompt(q, func(s []string) error {
		tick, err := strconv.ParseInt(s[0], 10, 64)
		if err != nil {
			return err
		}
		value, err := strconv.ParseFloat(s[1], 32)
		if err != nil {
			return err
		}
		return v.write(v.rev, func(root *aetext.Node) error {
			t := findTimelineNode(root, attr(l.node))
			if err := requireEditable(t); err != nil {
				return err
			}
			b := findTimelineNode(t, c.ID)
			i := slices.IndexFunc(b.Blocks, func(n *aetext.Node) bool { return tickOf(n, "at") == pos })
			k.At, k.Value = media.Tick(tick), float32(value)
			k.Bezier = s[2] == "bezier"
			k.Ease = curve.Linear
			if !k.Bezier {
				var ok bool
				k.Ease, ok = curve.ParseEasing(s[2])
				if !ok {
					return sequence.ErrWindow
				}
			}
			key := sequence.KeyNode(k)
			if i < 0 {
				b.Blocks = append(b.Blocks, key)
			} else {
				b.Blocks[i] = key
			}
			return nil
		})
	})
}

func (v *timeline) cueEnd(first int) int {
	t := tickOf(v.markers[first], "at")
	j := first + 1
	for j < len(v.markers) && tickOf(v.markers[j], "at") == t {
		j++
	}
	return j
}

func (v *timeline) pickCue(first int) {
	v.seek(tickOf(v.markers[first], "at"))
	cues := v.markers[first:v.cueEnd(first)]
	if len(cues) == 1 {
		v.markerDialog(attr(cues[0]))
		return
	}
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.marker", "Marker at cursor")
	ids := make([]string, len(cues))
	for i, n := range cues {
		ids[i] = attr(n)
	}
	q.add("ID", ids[0], ids...)
	v.prompt(q, func(args []string) error {
		if !slices.Contains(ids, args[0]) {
			return sequence.ErrOutside
		}
		v.markerDialog(args[0])
		return nil
	})
}

func (v *timeline) markerDialog(id string) {
	var q sequenceForm
	q.Title = i18n.Tr("editor.sequence.marker", "Marker at cursor")
	n := findTimelineNode(v.source, id)
	if n == nil {
		n = &aetext.Node{Head: "marker", Attrs: identity("Cue_" + fresh()[:8])}
		n.SetField("kind", aetext.String("signal"))
		n.SetField("target", aetext.String("cue"))
		n.SetField("at", aetext.Int(int64(v.cursor)))
		for _, x := range v.markers {
			if tickOf(x, "at") == v.cursor && tickOf(x, "order") >= tickOf(n, "order") {
				n.SetField("order", aetext.Int(int64(tickOf(x, "order"))+1))
			}
		}
	}
	q.add("ID", attr(n))
	timeLabel := i18n.Tr("editor.sequence.cursor", "Cursor")
	if len(sequence.MarkerGroup(v.source, n)) > 1 {
		timeLabel = i18n.Tr("editor.sequence.group_time", "Time for the whole group")
	}
	q.add(timeLabel, tickOf(n, "at"))
	q.add(i18n.Tr("editor.sequence.order", "Order"), tickOf(n, "order"))
	q.add(i18n.Tr("editor.sequence.type", "Type"), stringValue(n, "kind"), "signal", "set", "add", "request", "choice")
	q.add(i18n.Tr("editor.sequence.target", "Target"), stringValue(n, "target"))
	val := ""
	for _, key := range []string{"choices", "value"} {
		if value, ok := n.Field(key); ok {
			val = aetext.FormatValue(value)
		}
	}
	q.add(i18n.Tr("editor.sequence.payload", "Value or choices"), val)
	q.add(i18n.Tr("editor.sequence.group", "Group"), stringValue(n, "group"))
	q.add(i18n.Tr("editor.sequence.scope", "Scope"), stringValue(n, "scope"), "", "run", "attempt", "iteration", "world")
	q.add(i18n.Tr("editor.sequence.branch", "Branch"), stringValue(n, "branch"))
	q.add(i18n.Tr("editor.sequence.fact", "Required fact"), stringValue(n, "when"))
	equals := ""
	if value, ok := n.Field("equals"); ok {
		equals = aetext.FormatValue(value)
	}
	q.add(i18n.Tr("editor.sequence.equals", "Equals"), equals)
	names, graphs, current := storyChoices(v.ed, asset.ArtDialogue, n, "dialogue")
	if len(names) > 1 {
		q.add(i18n.Tr("editor.sequence.wait_dialogue", "Dialogue request · target is entry ID"), names[current], names...)
	}
	removeAt := len(q.Fields)
	remove := i18n.Tr("editor.sequence.remove", "Remove")
	if id != "" {
		q.add(i18n.Tr("editor.sequence.marker", "Marker at cursor"), "OK", "OK", remove)
	}
	v.prompt(q, func(s []string) error {
		if id != "" && s[removeAt] == remove {
			return v.write(v.rev, func(root *aetext.Node) error {
				root.Blocks = slices.DeleteFunc(root.Blocks, func(n *aetext.Node) bool { return n.Head == "marker" && attr(n) == id })
				return nil
			})
		}
		numbers, err := parseTicks(s[1:3])
		if err != nil {
			return err
		}
		return v.write(v.rev, func(root *aetext.Node) error {
			b := findTimelineNode(root, id)
			if id == "" {
				b = &aetext.Node{Head: "marker"}
				root.Blocks = append(root.Blocks, b)
			}
			b.Attrs = identity(s[0])
			if group := stringValue(b, "group"); group != "" && group == s[6] {
				for _, member := range sequence.MarkerGroup(root, b) {
					member.SetField("at", aetext.Int(int64(numbers[0])))
				}
			} else {
				b.SetField("at", aetext.Int(int64(numbers[0])))
			}
			b.SetField("order", aetext.Int(int64(numbers[1])))
			b.SetField("kind", aetext.String(s[3]))
			b.SetField("target", aetext.String(s[4]))
			if len(names) > 1 {
				ref, ok := graphs[s[11]]
				if !ok {
					return sequence.ErrOutside
				}
				setWait(b, "dialogue", ref)
			}
			b.RemoveField("value")
			b.RemoveField("choices")
			if s[5] != "" {
				value, err := aetext.ParseValue([]byte(s[5]), "marker")
				if err != nil {
					return err
				}
				key := "value"
				if s[3] == "choice" {
					key = "choices"
				}
				b.SetField(key, value)
			}
			optionalText(b, "group", s[6])
			optionalText(b, "scope", s[7])
			optionalText(b, "branch", s[8])
			optionalText(b, "when", s[9])
			b.RemoveField("equals")
			if s[10] != "" {
				value, err := aetext.ParseValue([]byte(s[10]), "equals")
				if err != nil {
					return err
				}
				b.SetField("equals", value)
			}
			return nil
		})
	})
}
