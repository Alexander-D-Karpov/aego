package assetops

import (
	"errors"
	"slices"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/refactor"
)

type Deletion struct {
	plan  *refactor.Deletion
	ids   []ids.AssetID
	paths []string
	owner *pipeline.Pipeline
}

func PlanDelete(ctx *context.Editor, list []ids.AssetID) (*Deletion, error) {
	plan, err := refactor.PlanDelete(ctx.Pipeline, list)
	if err != nil {
		return nil, err
	}
	d := &Deletion{plan: plan, ids: slices.Clone(list), paths: plan.Paths(), owner: ctx.Pipeline}
	if err := d.check(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Deletion) Bytes() int64     { return d.plan.Bytes() }
func (d *Deletion) Revision() string { return d.plan.Revision() }
func (d *Deletion) Paths() []string  { return slices.Clone(d.paths) }

func (d *Deletion) check(ctx *context.Editor) error {
	docs := ctx.Docs
	if ctx.Pipeline != d.owner || docs != nil && docs.InPlay() {
		return errors.New(i18n.Tr("editor.assetops.delete_context", "Stop Play and preview the deletion again in the original project."))
	}
	if docs == nil {
		return nil
	}
	for _, name := range d.paths {
		if err := checkSourceDocument(ctx, name); err != nil {
			return err
		}
		if docs.Find(name) != nil {
			return errors.New(i18n.Tr("editor.assetops.close_scene", "Close {path} before deleting or restoring it.", i18n.Str("path", name)))
		}
	}
	return nil
}

func (d *Deletion) apply(ctx *context.Editor, back bool) error {
	if err := d.check(ctx); err != nil {
		return err
	}
	batch, err := d.plan.Apply(ctx.Pipeline, back)
	if err != nil {
		return err
	}
	ctx.ApplyBatch(batch)
	if ctx.Docs != nil {
		for i, id := range d.ids {
			if !back {
				if err := ctx.Docs.CloseAsset(id, false); err != nil {
					ctx.Notify(context.LevelWarn, err.Error())
				}
			}
			if script := ctx.Docs.Script(d.paths[2*i]); script != nil {
				if back {
					ctx.Docs.KeepScript(script)
				} else {
					script.OnDisk = false
				}
			}
		}
	}
	return nil
}

func (o *Ops) Delete(ctx *context.Editor, d *Deletion) error {
	return o.ReplaceSources(func(back bool) error { return d.apply(ctx, back) })
}

func Delete(ctx *context.Editor, list []ids.AssetID) error {
	d, err := PlanDelete(ctx, list)
	if err != nil {
		return err
	}
	return d.apply(ctx, false)
}
