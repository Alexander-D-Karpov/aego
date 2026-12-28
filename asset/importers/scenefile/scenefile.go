package scenefile

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
)

type Importer struct {
	componentDeps func(*aetext.Node, map[ids.AssetID]bool) error
	kind          asset.ArtifactKind
	id            string
	ext           string
	heads         []string
}

func NewScene() *Importer {
	return &Importer{kind: asset.ArtScene, id: "scene", ext: ".aescene", heads: []string{"scene"}}
}

func NewPrefab() *Importer {
	return &Importer{kind: asset.ArtPrefab, id: "prefab", ext: ".aeprefab", heads: []string{"prefab", "scene"}}
}

// WithComponentDeps extends source dependency collection for packed component fields.
func (i *Importer) WithComponentDeps(collect func(*aetext.Node, map[ids.AssetID]bool) error) *Importer {
	i.componentDeps = collect
	return i
}

func (i *Importer) ID() string {
	return i.id
}

func (*Importer) SourceDependencies() bool { return true }
func (i *Importer) Version() int {
	return 5
}

func (i *Importer) Extensions() []string {
	return []string{i.ext}
}

func (i *Importer) Defaults() pipeline.Settings {
	return pipeline.Settings{}
}

func (i *Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	doc, err := aetext.Parse(ctx.Source, ctx.Path)
	if err != nil {
		return nil, errs.Wrap(err, errs.AssetImportFailed, "cannot parse the document")
	}
	if !slices.Contains(i.heads, doc.Head) {
		return nil, errs.New(errs.AssetImportFailed, "unexpected document root",
			log.F("path", ctx.Path), log.F("head", doc.Head), log.F("want", strings.Join(i.heads, " or ")))
	}
	deps := map[ids.AssetID]bool{}
	if err := i.collectDeps(doc, deps); err != nil {
		return nil, errs.Wrap(err, errs.AssetImportFailed, "cannot read tilemap dependencies")
	}
	list := make([]ids.AssetID, 0, len(deps))
	for id := range deps {
		list = append(list, id)
	}
	slices.SortFunc(list, func(a, b ids.AssetID) int { return strings.Compare(a.String(), b.String()) })
	encoded := aetext.EncodeAESC(doc)
	if _, err := aetext.DecodeAESC(encoded, ctx.Path); err != nil {
		return nil, errs.Wrap(err, errs.AssetImportFailed, "cannot encode the document")
	}
	return &pipeline.Result{
		Kind:      i.kind,
		Deps:      list,
		Artifacts: []pipeline.Produced{{Kind: i.kind, Data: encoded}},
	}, nil
}

func (i *Importer) collectDeps(n *aetext.Node, out map[ids.AssetID]bool) error {
	if i.componentDeps != nil && n.Head == "component" {
		if err := i.componentDeps(n, out); err != nil {
			return err
		}
	}
	for _, f := range n.Attrs {
		collectValue(f.Value, out)
	}
	for _, f := range n.Fields {
		collectValue(f.Value, out)
	}
	for _, b := range n.Blocks {
		if err := i.collectDeps(b, out); err != nil {
			return err
		}
	}
	return nil
}

func collectValue(v aetext.Value, out map[ids.AssetID]bool) {
	switch v.Kind {
	case aetext.VAsset:
		if id, err := ids.ParseAssetID(v.Str); err == nil && !id.IsZero() {
			out[id] = true
		}
	case aetext.VList:
		for _, item := range v.List {
			collectValue(item, out)
		}
	case aetext.VStruct:
		for _, f := range v.Obj {
			collectValue(f.Value, out)
		}
	}
}
