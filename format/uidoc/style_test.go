package uidoc

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func TestStyleSources(t *testing.T) {
	theme := mustParse(t, strings.Replace(sample, "size=", `styles=[{kind=button fill=#222222ff borderWidth=2}, {kind=button variant="ok" fill=#333333ff}, {kind=button state=pressed fill=#444444ff}, {kind=button state=disabled fill=#555555ff}, {kind=button state=focus focusColor=#ff0000ff}] size=`, 1))
	src := strings.NewReplacer("size=", `theme=asset("00000000000000000000000000000002") size=`, "text=\"Confirm\"", `variant="ok" fill=#777777ff text="Confirm"`).Replace(sample)
	doc := mustParse(t, src)
	mount := files{ids.AssetID{Lo: 2}: theme.Binary()}
	build := func(d *Document) *Template {
		mount[ids.AssetID{Lo: 1}] = d.Binary()
		p, err := Expand(ids.AssetID{Lo: 1}, mount)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	tpl := build(doc)
	var layers []string
	st := tpl.Items[1].Style(Focus|Pressed|Selected, func(l string, mask Property) {
		if mask&Fill != 0 {
			layers = append(layers, l)
		}
	})
	if !slices.Equal(layers, []string{"base", "theme", "variant", "pressed", "local"}) || st.Fill != mathx.ColorRGB8(119, 119, 119) || st.Focus != mathx.ColorRGB8(255, 0, 0) || st.BorderWidth != 2 {
		t.Fatal(layers, st)
	}
	reset, err := doc.ResetStyle(doc.Elements[1].ID, "fill")
	if err != nil {
		t.Fatal(err)
	}
	after := build(reset)
	if after.Items[1].Style(Pressed|Disabled, nil).Fill != mathx.ColorRGB8(85, 85, 85) || after.Items[1].Style(Pressed, nil).Fill != mathx.ColorRGB8(68, 68, 68) || after.Items[1].Style(0, nil).Fill != mathx.ColorRGB8(51, 51, 51) {
		t.Fatal("disabled state or inherited fill")
	}
	if tpl.Items[2].Style(0, nil) != after.Items[2].Style(0, nil) || tpl.Items[1].Style(0, nil).Fill != st.Fill {
		t.Fatal("override modified the theme or another instance")
	}
	mount[ids.AssetID{Lo: 2}] = doc.Binary()
	if _, err := Expand(ids.AssetID{Lo: 1}, mount); err == nil {
		t.Fatal("theme cycle accepted")
	}
}
