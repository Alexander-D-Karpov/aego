//go:build !js

package editor

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/ui/core"
)

type takeControls struct {
	saved          string
	rev            uint64
	fields, values []string
}

func (t *takeControls) close(v *timeline) {
	if j, ok := v.ed.SequenceCapture.(*takeJob); ok && j.view == v {
		j.Close()
	}
}

func (t *takeControls) draw(v *timeline, ui *core.Context, r mathx.Rect) mathx.Rect {
	button := func(key, icon, label string) bool {
		b := r
		b.W = min(r.W/2, max(40, ui.TextSize(label).X+36))
		b.X += r.W - b.W
		r.W -= b.W + 6
		return captionButton(ui, ui.ID(key), b, icon, label)
	}
	if j, ok := v.ed.SequenceCapture.(*takeJob); ok {
		n := j.worker.count.Load()
		label := fmt.Sprintf("%s %d/%d", i18n.Tr("editor.record.abort", "Cancel"), n, j.worker.options.plan.Frames())
		if button("seq.cancel", "ui.close", label) {
			j.cancel()
		}
		return r
	}
	if button("seq.export", "view.save_take", i18n.Tr("editor.record.export", "Export range")) {
		v.editErr = v.exportRange()
	}
	if t.saved != "" && button("seq.open", "file.open", i18n.Tr("editor.record.result", "Open result")) {
		v.editErr = sysopen.Open(t.saved)
	}
	return r
}

func (v *timeline) exportRange() error {
	d := v.ed.Doc()
	if d == nil || v.ed.Docs.InPlay() {
		return fmt.Errorf("%s", i18n.Tr("editor.sequence.need_scene", "Open a scene and stop Play before previewing."))
	}
	if v.linkErr != nil {
		return v.linkErr
	}
	sc := d.Scene()
	rev := sc.Revision()
	var q sequenceForm
	q.Title = i18n.Tr("editor.record.export", "Export range") + " · " + stamp(v.from) + " – " + stamp(v.to)
	q.Message = i18n.Tr("editor.record.take_hint", "Select a route and bind scene nodes. Blank initial values stay unset. Leave the folder blank to use .aego/captures.")
	q.add(i18n.Tr("editor.record.resolution", "Width × height"), "1280x720")
	rate := v.program.Rate()
	q.add("FPS (p/q)", fmt.Sprintf("%d/%d", rate.Num, rate.Den))
	q.add(i18n.Tr("editor.record.format", "File format"), "MKV", "MKV", "PNG")
	toggle := []string{i18n.Tr("editor.record.include", "Include"), i18n.Tr("editor.record.omit", "Exclude")}
	q.add(i18n.Tr("editor.record.audio", "Audio")+" · PCM 48 kHz", toggle[0], toggle...)
	q.add("HUD", toggle[1], toggle...)
	q.add(i18n.Tr("editor.record.captions", "Captions"), toggle[0], toggle...)
	var sheet lineSheet
	sheet.readLanguages(v.ed)
	if sheet.issue != nil {
		return sheet.issue
	}
	var languages []string
	locale := ""
	if sheet.table != nil {
		locale = sheet.table.Default
		for _, l := range sheet.table.Languages {
			languages = append(languages, l.Tag)
		}
	}
	q.add(i18n.Tr("editor.record.language", "Language"), locale, languages...)
	q.add(i18n.Tr("editor.record.output", "Output folder"), "")
	roles := v.program.Roles()
	for _, role := range roles {
		h := sc.Child(sc.Root(), role.ID)
		if b := v.actors[role.ID]; b.doc == d.ID && !b.node.IsZero() {
			h = sc.Handle(b.node)
		}
		path := ""
		if !h.IsZero() {
			path = sc.Path(h)
		}
		q.add(i18n.Tr("editor.record.bind", "Node path")+" · "+role.ID, path)
	}
	fields := v.program.TakeInputs()
	unset := i18n.Tr("editor.record.pick", "Choose…")
	for _, c := range fields.Choices {
		q.add(i18n.Tr("editor.record.choice", "Choice")+" · "+c.ID, unset, append([]string{unset}, c.Options...)...)
	}
	for _, k := range fields.Requests {
		q.add(i18n.Tr("editor.record.request", "Prepared request")+" · "+k, toggle[1], toggle...)
	}
	for _, k := range fields.Globals {
		q.add(i18n.Tr("editor.record.initial", "Initial value")+" · "+k, "")
	}
	for _, k := range fields.Flags {
		q.add(i18n.Tr("editor.record.flag", "Enable node · /path or !/path")+" · "+k, "")
	}
	q.add(i18n.Tr("editor.record.source", "Camera output"), i18n.Tr("editor.record.shots", "Sequence shots"), i18n.Tr("editor.record.shots", "Sequence shots"), i18n.Tr("editor.record.all_views", "All active views"))
	t := &v.takes
	if t.rev == v.rev && slices.Equal(t.fields, q.Fields) {
		for i, s := range t.values {
			if len(q.Choices[i]) == 0 || slices.Contains(q.Choices[i], s) {
				q.Values[i] = s
			}
		}
	}
	from, to := v.from, v.to
	v.prompt(q, func(args []string) error {
		if v.ed.Doc() != d || d.Scene() != sc || sc.Revision() != rev {
			return sequence.ErrStale
		}
		t.rev, t.fields, t.values = v.rev, slices.Clone(q.Fields), slices.Clone(args)
		x, y, ok := strings.Cut(strings.NewReplacer("×", "x", "X", "x").Replace(args[0]), "x")
		if !ok {
			return capture.ErrFormat
		}
		w, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return capture.ErrFormat
		}
		h, err := strconv.Atoi(strings.TrimSpace(y))
		if err != nil {
			return capture.ErrFormat
		}
		fps, err := readRate(args[1])
		if err != nil {
			return err
		}
		format := matroska.Format{Width: w, Height: h}
		if args[3] == toggle[0] {
			format.Rate = 48000
			format.Channels = 2
		}
		plan, err := capture.NewPlan(capture.Config{Format: format, FPS: fps, In: from, Out: to})
		if err != nil {
			return err
		}
		o := takeOptions{plan: plan, frames: args[2] == "PNG", hud: args[4] == toggle[0], captions: args[5] == toggle[0], language: args[6], directory: args[7],
			route: sequence.Route{Answers: map[string]string{}, Ready: map[string]bool{}}, facts: map[string]aetext.Value{}, actors: map[string]roleBinding{}}
		if o.directory != "" && !filepath.IsAbs(o.directory) {
			return fmt.Errorf("%s", i18n.Tr("editor.record.absolute", "Choose an absolute output path."))
		}
		i := 8
		for _, role := range roles {
			path := args[i]
			i++
			if path == "" && (role.Optional || role.Kind == "bus" || role.Kind == "sequence") {
				continue
			}
			n := sc.Find(sc.Root(), path)
			if path == "" || !narrative.MatchesRole(sc, n, role.Kind) {
				return fmt.Errorf("%s · %s", role.ID, i18n.Tr("editor.record.bad_node", "Choose a compatible node in the current scene."))
			}
			o.actors[role.ID] = roleBinding{d.ID, sc.ID(n)}
		}
		for _, c := range fields.Choices {
			if args[i] != unset {
				o.route.Answers[c.ID] = args[i]
			}
			i++
		}
		for _, k := range fields.Requests {
			o.route.Ready[k] = args[i] == toggle[0]
			i++
		}
		for _, k := range fields.Globals {
			if args[i] != "" {
				value, err := aetext.ParseValue([]byte(args[i]), k)
				if err != nil {
					return err
				}
				o.facts[k] = value
			}
			i++
		}
		for _, k := range fields.Flags {
			path := args[i]
			i++
			if path == "" {
				continue
			}
			path, invert := strings.CutPrefix(path, "!")
			h := sc.Find(sc.Root(), path)
			if path == "" || h.IsZero() || h == sc.Root() {
				return fmt.Errorf("%s · %s", k, i18n.Tr("editor.record.bad_node", "Choose a compatible node in the current scene."))
			}
			for _, b := range o.flags {
				if b.actor.node == sc.ID(h) {
					return fmt.Errorf("sequence: %s and %s both control %q", k, b.key, path)
				}
			}
			o.flags = append(o.flags, takeFlag{k, roleBinding{d.ID, sc.ID(h)}, invert})
		}
		o.allViews = args[i] == i18n.Tr("editor.record.all_views", "All active views")
		return v.startTake(o)
	})
	return nil
}
