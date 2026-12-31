package gameui

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/text/shaped"
	"go.akarpov.ru/aego/ui/draw"
)

type FaceUse struct {
	ID      ids.AssetID
	Metrics shaped.Metrics
	Glyphs  int
}

type FontPreview struct {
	store                 fontStore
	run                   textRun
	faces                 shaped.Family
	revision              uint32
	version               uint64
	Used                  []FaceUse
	Missing, Pages, Bytes int
	Problem               error
}

func (p *FontPreview) Close() { p.store.close(); *p = FontPreview{} }

func (p *FontPreview) Draw(list *draw.List, area mathx.Rect, r *render.Renderer, src asset.Resolver, profile fontpack.Profile, version uint64) error {
	source, ok := src.(fontSource)
	if !ok {
		return fmt.Errorf("prepared fonts unavailable")
	}
	rev := src.Generation()
	if r != nil {
		h := Host{fonts: p.store}
		h.prepare(nil, r)
		p.store = h.fonts
	}
	if p.revision != rev || p.version != version || p.faces == nil {
		p.faces = nil
		p.Used = nil
		p.Problem = nil
		if err := profile.Validate(); err != nil {
			return err
		}
		var family shaped.Family
		for _, member := range profile.Ordered() {
			id, _ := ids.ParseAssetID(member.Asset)
			face, err := p.store.load(source, id, rev)
			if err != nil {
				return err
			}
			p.Used = append(p.Used, FaceUse{ID: id, Metrics: face.Metrics()})
			family = append(family, face.Limit(member.Ranges))
		}
		p.faces = family
		p.revision, p.version = rev, version
		p.run = textRun{}
		p.Problem = p.store.checkString(family, "", "input", profile.Input)
	}
	req := shaped.Request{Text: profile.Samples, Size: profile.Size, Leading: profile.Leading, Width: max(1, area.W)}
	if p.run.run != req {
		l, err := p.store.shaper.Layout(p.faces, req)
		if err != nil {
			return err
		}
		p.run = textRun{run: req, layout: &l, size: mathx.Vec2{X: l.Width, Y: l.Height}}
		for i, face := range p.faces {
			p.Used[i].Glyphs = 0
			for _, g := range l.Glyphs {
				if g.Face == face {
					p.Used[i].Glyphs++
				}
			}
		}
		p.Missing = l.Missing
	}
	if list != nil && r != nil {
		list.PushClip(area)
		err := p.store.paint(list, area, &p.run, uidoc.Style{Ink: mathx.White}, 1)
		list.PopClip()
		if err != nil {
			return err
		}
	}
	p.Pages = p.store.atlas.Pages()
	p.Bytes = p.store.bytes + p.Pages*4*shaped.PageSize*shaped.PageSize
	return nil
}
