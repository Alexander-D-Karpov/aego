package uidoc

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func templateFor(t *testing.T, src string) *Template {
	t.Helper()
	d := mustParse(t, src)
	id := ids.AssetID{Lo: 1}
	tpl, err := Expand(id, files{id: d.Binary()})
	if err != nil {
		t.Fatal(err)
	}
	return tpl
}
func box(x, y, w, h float32) mathx.Rect { return mathx.Rect{X: x, Y: y, W: w, H: h} }
func pass(w, h float32) Pass {
	r := box(0, 0, w, h)
	return Pass{Canvas: r, Safe: r, Output: r}
}

func TestFlexAndWrap(t *testing.T) {
	tpl := templateFor(t, strings.NewReplacer("children=", "flow=row gap=10 padding=[5,2,5,2] align=center children=", "rect=[0,10,300,80]", "width=fill weight=[2,0] max=[50,0] preferred=[0,20]", "rect=[0,100,300,80]", "width=fill preferred=[0,16]").Replace(sample))
	b := tpl.Layout(nil, pass(220, 60))
	if b[1].Bounds != box(5, 20, 50, 20) || b[2].Bounds != box(65, 22, 150, 16) {
		t.Fatalf("capped allocation %v %v", b[1], b[2])
	}
	tpl.Items[0].Element.Layout = Layout{Flow: "row", Overflow: "shrink"}
	tpl.Items[1].Element.Layout.X = Axis{Min: 80, Preferred: 100}
	tpl.Items[2].Element.Layout.X = Axis{Min: 20, Preferred: 100}
	b = tpl.Layout(b, pass(120, 60))
	if b[1].Bounds.W != 80 || b[2].Bounds.W != 40 {
		t.Fatalf("minimum redistribution %v %v", b[1], b[2])
	}
	tpl.Items[0].Element.Layout = Layout{Flow: "row", Overflow: "wrap", Gap: 5}
	b = tpl.Layout(b, pass(155, 90))
	if b[2].Bounds != box(0, 25, 100, 16) {
		t.Fatal("wrap", b[2])
	}
	tpl.Items[0].Element.Layout = Layout{Flow: "grid", MinColumn: 80, Gap: 5, Align: "stretch"}
	tpl.Items[1].Element.Layout.X = Axis{}
	tpl.Items[2].Element.Layout.X = Axis{}
	b = tpl.Layout(b, pass(201, 90))
	if b[1].Bounds.W != 98 || b[2].Bounds.X != 103 {
		t.Fatal("grid", b)
	}
	b = tpl.Layout(b, pass(160, 90))
	if b[2].Bounds != box(0, 25, 160, 16) {
		t.Fatal("adaptive grid", b)
	}
}

func TestAnchorsAndCycle(t *testing.T) {
	tpl := templateFor(t, strings.Replace(sample, "rect=[0,10,300,80]", "anchors=[0,1,1,1] offsets=[10,-20,-10,0] pivot=[0,1] preferred=[0,60]", 1))
	b := tpl.Layout(nil, pass(700, 350))
	if b[1].Bounds != box(10, 270, 680, 60) {
		t.Fatal("stretch", b[1])
	}
	tpl.Items[0].Element.Layout = Layout{Flow: "column", X: Axis{Mode: "auto"}}
	tpl.Items[1].Element.Layout = Layout{X: Axis{Mode: "percent", Percent: .5}, Y: Axis{Mode: "auto"}}
	p := pass(700, 350)
	p.Measure = func(i int, width float32) mathx.Vec2 {
		if i != 1 {
			return mathx.Vec2{}
		}
		if width < 0 {
			return mathx.Vec2{X: 420}
		}
		if width != 210 {
			t.Fatalf("premature height measurement %v", width)
		}
		return mathx.Vec2{Y: 40}
	}
	b = tpl.Layout(b, p)
	if !b[0].PercentFallback || b[0].Bounds.W != 420 || b[1].Bounds.W != 210 || b[2].Bounds.Y != 40 {
		t.Fatal("auto cycle", b)
	}
}

func TestNestedScroll(t *testing.T) {
	tpl := &Template{Items: []Placement{
		{Parent: -1, Element: Element{Visible: true, Layout: Layout{Flow: "scroll"}}},
		{Parent: 0, Element: Element{Visible: true, Bounds: box(20, 30, 100, 100), Layout: Layout{Flow: "scroll"}}},
		{Parent: 1, Element: Element{Visible: true, Bounds: box(50, 50, 120, 120)}},
	}}
	p := pass(100, 100)
	p.Scroll = func(i int) mathx.Vec2 { return mathx.Vec2{X: 100, Y: 55} }
	b := tpl.Layout(nil, p)
	if b[2].Bounds != box(-20, -5, 120, 120) || b[2].Clip != box(0, 0, 100, 100) || b[0].Scroll.X != 20 || b[1].Scroll.X != 70 {
		t.Fatal(b)
	}
	p.Scroll = func(i int) mathx.Vec2 { return mathx.Vec2{} }
	b = tpl.Layout(b, p)
	if b[2].Clip != box(70, 80, 30, 20) {
		t.Fatal("scrolled child outside clip", b)
	}
}

func TestViewportInputAndSplit(t *testing.T) {
	d := mustParse(t, sample)
	for _, r := range []mathx.Rect{box(0, 0, 1280, 720), box(0, 0, 1920, 1080), box(0, 0, 360, 800), box(0, 0, 800, 360), box(0, 0, 391, 457)} {
		for _, dpr := range []float32{1, 1.25, 2} {
			t.Run(fmt.Sprintf("%gx%g-%g", r.W, r.H, dpr), func(t *testing.T) {
				s := Surface{Input: box(17, 85, r.W/dpr, r.H/dpr), Pixels: r}
				v := d.Viewport(s, r, 1, 1, 0)
				if r.W == 1920 && v.Scale != 1.5 {
					t.Fatal(v.Scale)
				}
				for _, point := range []mathx.Vec2{v.Canvas.Center(), {X: v.Canvas.X + 100, Y: v.Canvas.Y + 22}} {
					back, ok := v.Pointer(v.ToInput(point))
					if !ok || math.Abs(float64(back.X-point.X))+math.Abs(float64(back.Y-point.Y)) > .001 {
						t.Fatal("pointer", v, point, back)
					}
				}
				if _, ok := v.Pointer(mathx.Vec2{}); ok {
					t.Fatal("outside panel")
				}
			})
		}
	}
	r := box(0, 0, 1001, 720)
	left, right := Fraction(r, box(0, 0, .5, 1)), Fraction(r, box(.5, 0, .5, 1))
	if left.W != 501 || right.X != 501 || right.W != 500 {
		t.Fatal(left, right)
	}
	s := Surface{Input: r, Pixels: r, Safe: box(17, 0, 984, 720)}
	d.Scaling = Scaling{Responsive: true, Mode: "constant"}
	a, b := d.Viewport(s, left, 1, 1, 0), d.Viewport(s, right, 1, 1, 0)
	if a.Safe != box(17, 0, 484, 720) || b.Safe != right {
		t.Fatal("cutout on internal edge", a.Safe, b.Safe)
	}
	point := mathx.Vec2{X: 501, Y: 50}
	_, l := a.Pointer(point)
	_, rr := b.Pointer(point)
	if l || !rr {
		t.Fatal("split seam", l, rr)
	}
	if _, ok := d.Viewport(Surface{}, r, 1, 1, 0).Pointer(point); ok {
		t.Fatal("minimized")
	}
}

func TestLayoutValidation(t *testing.T) {
	for _, bad := range []string{"min=[18,0] max=[10,1]", "flow=anything", "columns=0", "anchors=[0.8,0,0.1,1]", "height=0", "overflow=expand", "aspect=0", "padding=[1,2,-1,4]", "pivot=[0,2]"} {
		if _, err := Parse([]byte(strings.Replace(sample, "children=", bad+" children=", 1)), "test"); err == nil {
			t.Error(bad)
		}
	}
}

func TestRTLFlowPreservesManualPlacement(t *testing.T) {
	t1 := templateFor(t, strings.Replace(sample, "children=", "flow=row children=", 1))
	r := pass(700, 200)
	ltr := t1.Layout(nil, r)
	r.RTL = true
	rtl := t1.Layout(nil, r)
	if !rtl[1].Mirrored || rtl[1].Bounds.X <= rtl[2].Bounds.X || ltr[1].Bounds.X >= ltr[2].Bounds.X {
		t.Fatal("row order", ltr, rtl)
	}
	t2 := templateFor(t, sample)
	if b := t2.Layout(nil, r); b[1].Mirrored || b[1].Bounds != t2.Layout(nil, pass(700, 200))[1].Bounds {
		t.Fatal("manual placement mirrored")
	}
}
