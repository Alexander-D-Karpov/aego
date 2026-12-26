package uidoc

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

type Insets struct{ Left, Top, Right, Bottom float32 }

func (i Insets) inset(r mathx.Rect) mathx.Rect {
	return mathx.Rect{X: r.X + i.Left, Y: r.Y + i.Top, W: max(0, r.W-i.Left-i.Right), H: max(0, r.H-i.Top-i.Bottom)}
}

type Axis struct {
	Mode                                         string
	Min, Preferred, Max, Weight, Shrink, Percent float32
}

type Layout struct {
	X, Y                                           Axis
	Padding, Margin, Offset                        Insets
	AnchorMin, AnchorMax, Pivot                    mathx.Vec2
	Anchored, FullBleed                            bool
	Flow, Align, Justify, Overflow                 string
	Gap, Aspect, MinColumn, ColumnBelow, HideBelow float32
	Columns                                        int
}

func scalar(v aetext.Value, dst *float32, lo, hi float32) bool {
	if v.Kind != aetext.VFloat && v.Kind != aetext.VInt {
		return false
	}
	f := v.AsFloat()
	if !(f >= float64(lo) && f <= float64(hi)) {
		return false
	}
	*dst = float32(f)
	return true
}

func (l *Layout) parse(n *aetext.Node) error {
	for _, f := range n.Fields {
		v := f.Value
		var a [4]float32
		bad := func() error { return fmt.Errorf("invalid layout property %s", f.Name) }
		switch f.Name {
		case "flow", "align", "justify", "overflow", "width", "height":
			var dst *string
			var options []string
			switch f.Name {
			case "flow":
				dst, options = &l.Flow, []string{"free", "overlay", "row", "column", "grid", "scroll"}
			case "align", "justify":
				dst, options = &l.Align, []string{"start", "center", "end", "stretch"}
				if f.Name == "justify" {
					dst = &l.Justify
					options = options[:3]
				}
			case "overflow":
				dst, options = &l.Overflow, []string{"clip", "shrink", "wrap", "scroll"}
			case "width", "height":
				dst, options = &l.X.Mode, []string{"fixed", "auto", "fill", "percent"}
				if f.Name == "height" {
					dst = &l.Y.Mode
				}
			}
			if v.Kind != aetext.VIdent || !slices.Contains(options, v.Ident) {
				return bad()
			}
			*dst = v.Ident
		case "padding", "margin", "offsets", "anchors":
			if !numbers(v, a[:]) {
				return bad()
			}
			if f.Name != "offsets" && min(a[0], a[1], a[2], a[3]) < 0 {
				return bad()
			}
			i := Insets{a[0], a[1], a[2], a[3]}
			switch f.Name {
			case "padding":
				l.Padding = i
			case "margin":
				l.Margin = i
			case "offsets":
				l.Offset = i
			case "anchors":
				if a[0] > a[2] || a[1] > a[3] || a[2] > 1 || a[3] > 1 {
					return bad()
				}
				l.Anchored = true
				l.AnchorMin, l.AnchorMax = mathx.Vec2{X: a[0], Y: a[1]}, mathx.Vec2{X: a[2], Y: a[3]}
			}
		case "pivot", "min", "preferred", "max", "weight", "shrink", "percent":
			if !numbers(v, a[:2]) || min(a[0], a[1]) < 0 {
				return bad()
			}
			x, y := a[0], a[1]
			switch f.Name {
			case "pivot":
				if max(x, y) > 1 {
					return bad()
				}
				l.Pivot = mathx.Vec2{X: x, Y: y}
			case "min":
				l.X.Min, l.Y.Min = x, y
			case "preferred":
				l.X.Preferred, l.Y.Preferred = x, y
			case "max":
				l.X.Max, l.Y.Max = x, y
			case "weight":
				l.X.Weight, l.Y.Weight = x, y
			case "shrink":
				l.X.Shrink, l.Y.Shrink = x, y
			case "percent":
				if max(x, y) > 1 {
					return bad()
				}
				l.X.Percent, l.Y.Percent = x, y
			}
		case "gap", "aspect", "minColumn", "columnBelow", "hideBelow":
			var k float32
			if !scalar(v, &k, 0, 1<<20) {
				return bad()
			}
			switch f.Name {
			case "gap":
				l.Gap = k
			case "aspect":
				if k < 1.0/1024 || k > 1024 {
					return bad()
				}
				l.Aspect = k
			case "minColumn":
				l.MinColumn = k
			case "columnBelow":
				l.ColumnBelow = k
			case "hideBelow":
				l.HideBelow = k
			}
		case "columns":
			if v.Kind != aetext.VInt || v.Int < 1 || v.Int > MaxElements {
				return bad()
			}
			l.Columns = int(v.Int)
		case "fullBleed":
			if v.Kind != aetext.VBool {
				return bad()
			}
			l.FullBleed = v.Bool
		}
	}
	if l.X.Max > 0 && l.X.Min > l.X.Max || l.Y.Max > 0 && l.Y.Min > l.Y.Max {
		return fmt.Errorf("layout minimum exceeds maximum")
	}
	return nil
}
