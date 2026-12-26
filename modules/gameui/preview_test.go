package gameui

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestPreviewIsolatedInteraction(t *testing.T) {
	_, _, original := controls(t, controlSource(
		"button action=\"play\" rect=[20,20,100,40]",
		"checkbox rect=[150,20,100,40] bindings=[{source=setting path=\"audio.demo\" target=checked mode=commit}]",
	))
	var p Preview
	defer p.Close()
	opts := PreviewOptions{Size: mathx.Vec2{X: 400, Y: 240}, Interact: true, Inputs: map[string]schema.Value{"setting.audio.demo": schema.Bool(false)}}
	rect := mathx.Rect{X: 80, Y: 25, W: 200, H: 120}
	draw := func() {
		p.Configure(opts)
		if _, err := p.Draw(nil, rect, .5, nil, original.template, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	draw()
	var in raw.State
	click := func(x float32) {
		point := mathx.Vec2{X: 80 + x*.5, Y: 45}
		in.BeginFrame()
		in.ApplyMouseDown(point, raw.MouseLeft)
		p.Interact(&in, rect, .016)
		if in.MousePos() != point {
			t.Fatal("consumed caller input")
		}
		in.BeginFrame()
		in.ApplyMouseUp(point, raw.MouseLeft)
		p.Interact(&in, rect, .016)
		draw()
	}
	if n := p.Neighbors(1); n.Right != original.template.Items[2].Key || n.Next != n.Right {
		t.Fatalf("preview navigation %+v", n)
	}
	click(50)
	if p.LastAction() != "play" {
		t.Fatalf("action %q", p.LastAction())
	}
	click(200)
	if !p.Elements()[2].Checked || original.state[2].checked || opts.Inputs["setting.audio.demo"].I != 0 {
		t.Fatal("preview did not isolate checkbox")
	}
	opts.Interact = false
	draw()
	if p.Elements()[2].Checked || p.LastAction() != "" {
		t.Fatal("leaked preview state")
	}
}
