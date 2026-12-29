package export

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

const CodePreflight = "EXP016"

// Preflight measures selected resources without compiling or claiming a target binary.
type Preflight struct {
	Screens       []ScreenCheck `json:"screens,omitempty"`
	CanBuild      bool          `json:"canBuild"`
	PreparedBytes int64         `json:"preparedBytes"`
	UIDocuments   int           `json:"uiDocuments"`
	DirectTouch   bool          `json:"directTouch"`
	InputActions  int           `json:"inputActions"`
	UIScale       float64       `json:"uiScale,omitempty"`
	RenderScale   float64       `json:"renderScale,omitempty"`
}

// ScreenCheck describes the authored layout before scripts, text measurement and scrolling.
type ScreenCheck struct {
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Controls int    `json:"controls"`
	MinSide  int    `json:"minSidePx,omitempty"`
	Source   string `json:"source,omitempty"`
	Element  string `json:"element,omitempty"`
}

func (v *ScreenCheck) inspect(t *uidoc.Template, source string, scale float32, boxes []uidoc.Box) []uidoc.Box {
	area := mathx.Rect{W: float32(v.Width), H: float32(v.Height)}
	view := t.Root.Viewport(uidoc.Surface{Input: area, Pixels: area}, area, scale, 1, 0)
	boxes = t.Arrange(boxes, area, view.Scale)
	for i, b := range boxes {
		if !b.Visible || !b.Enabled || !t.Items[i].Element.Control.Focusable {
			continue
		}
		side := int(math.Round(float64(min(b.Clip.W, b.Clip.H))))
		if side <= 0 {
			continue
		}
		v.Controls++
		key := t.Items[i].Key.String()
		if v.MinSide == 0 || side < v.MinSide || side == v.MinSide && (source < v.Source || source == v.Source && key < v.Element) {
			v.MinSide, v.Source, v.Element = side, source, key
		}
	}
	return boxes
}

func (j *job) checkServerScene(sc *scene.Scene, file string) []problems.Diagnostic {
	var out []problems.Diagnostic
	seen := map[string]bool{}
	for _, h := range sc.PreOrder() {
		sc.ComponentsOf(h, func(id schema.TypeID) {
			td, ok := sc.Registry().ByID(id)
			if !ok || td.Owner == "" || seen[td.Owner] || slices.Contains(j.rep.Modules, td.Owner) {
				return
			}
			seen[td.Owner] = true
			issue := diag(CodePreflight, problems.Error, fmt.Sprintf("%s needs %s, which is unavailable in the headless catalog", td.FullName, td.Owner), file)
			issue.Subject.Node = sc.ID(h)
			out = append(out, issue)
		})
	}
	return out
}

func (j *job) checkResources() []problems.Diagnostic {
	pre := &Preflight{}
	j.rep.Preflight = pre
	j.rep.Out = ""
	var out []problems.Diagnostic
	report := func(severity problems.Severity, message string) {
		out = append(out, diag(CodePreflight, severity, message, project.FileName))
	}
	type block struct {
		kind   asset.ArtifactKind
		digest [sha256.Size]byte
	}
	seen := map[block]bool{}
	if j.profile == project.BuildMobile {
		pre.RenderScale, pre.UIScale = 1, 1
		if j.defaults != nil {
			if display := j.defaults.Block("display", ""); display != nil {
				if scale, ok := display.Field("renderScale"); ok {
					pre.RenderScale = scale.AsFloat()
				}
				if scale, ok := display.Field("uiScale"); ok {
					pre.UIScale = scale.AsFloat()
				}
			}
		}
		pre.Screens = []ScreenCheck{{Width: 360, Height: 800}, {Width: 800, Height: 360}}
	}
	res := &resolver{s: j.snap}
	var boxes []uidoc.Box
	for _, e := range j.snap.idx.Entries() {
		if j.ctx().Err() != nil {
			return out
		}
		if e.Missing || e.Error != "" || j.snap.exportSkip(e) || j.selection.excluded[e.ID] {
			continue
		}
		if e.Kind == asset.ArtUIDocument {
			pre.UIDocuments++
			if len(pre.Screens) > 0 {
				tpl, err := uidoc.Expand(e.ID, res)
				if err != nil {
					out = append(out, diag(CodePreflight, problems.Error, "cannot measure UI layout: "+firstLine(err.Error()), e.Source))
				} else {
					for i := range pre.Screens {
						boxes = pre.Screens[i].inspect(tpl, e.Source, float32(pre.UIScale), boxes)
					}
				}
			}
		}
		for _, a := range e.Artifacts {
			digest, ok := j.snap.content[a.Path]
			if !ok {
				out = append(out, diag(CodePreflight, problems.Error, "no captured artifact for "+e.Source, e.Source))
				continue
			}
			key := block{a.Kind, digest}
			if seen[key] {
				continue
			}
			seen[key] = true
			if a.Size < 0 || a.Size > math.MaxInt64-pre.PreparedBytes {
				report(problems.Error, "invalid prepared resource size for "+e.Source)
				return out
			}
			pre.PreparedBytes += a.Size
		}
	}
	if max := j.opt.MaxBytes; max > 0 && pre.PreparedBytes > max {
		report(problems.Error, fmt.Sprintf("prepared resources use %d bytes, exceeding the %d byte budget", pre.PreparedBytes, max))
	}
	if j.profile == project.BuildServer {
		if j.native {
			report(problems.Error, "the built-in headless catalog cannot validate project-specific native modules")
		}
		return out
	}
	pre.DirectTouch = j.p.Window.DirectTouch
	if input := j.p.Block("input"); input != nil {
		for _, b := range input.Blocks {
			if b.Head == "action" {
				pre.InputActions++
			}
		}
	}
	if !pre.DirectTouch {
		report(problems.Warning, "check touch input on a small screen. Direct touch is disabled")
	}
	if pre.UIDocuments == 0 {
		report(problems.Warning, "no UI documents found. Review the game's touch controls")
	} else {
		for _, v := range pre.Screens {
			if v.Controls == 0 {
				report(problems.Warning, fmt.Sprintf("no visible controls with a measurable touch area at %d×%d. Check the in-game layout", v.Width, v.Height))
			}
		}
	}
	if pre.InputActions == 0 {
		report(problems.Warning, "no input actions declared. Check how players control the game")
	}
	return out
}
