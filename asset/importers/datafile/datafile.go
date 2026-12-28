package datafile

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
)

type Importer struct {
	kind asset.ArtifactKind
	id   string
	ext  string
	head string
}

func NewData() *Importer {
	return &Importer{kind: asset.ArtData, id: "data", ext: ".aedata", head: "data"}
}

func NewTable() *Importer {
	return &Importer{kind: asset.ArtTable, id: "table", ext: ".aetable", head: "table"}
}

func (i *Importer) ID() string             { return i.id }
func (*Importer) SourceDependencies() bool { return true }
func (i *Importer) Version() int {
	if i.kind == asset.ArtData {
		return 2
	}
	return 1
}
func (i *Importer) Extensions() []string        { return []string{i.ext} }
func (i *Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }

func (i *Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	doc, err := aetext.Parse(ctx.Source, ctx.Path)
	if err != nil {
		return nil, errs.Wrap(err, errs.AssetImportFailed, "cannot parse the document")
	}
	if doc.Head != i.head {
		return nil, errs.New(errs.AssetImportFailed, "unexpected document root", log.F("path", ctx.Path), log.F("head", doc.Head), log.F("want", i.head))
	}
	if v, ok := doc.Attr("type"); !ok || v.Str == "" {
		return nil, errs.New(errs.AssetImportFailed, "the document needs a type attribute", log.F("path", ctx.Path))
	}
	list := asset.DataDependencies(doc, ctx.ID)
	return &pipeline.Result{
		Kind:      i.kind,
		Deps:      list,
		Artifacts: []pipeline.Produced{{Kind: i.kind, Data: aetext.Write(doc)}},
	}, nil
}
