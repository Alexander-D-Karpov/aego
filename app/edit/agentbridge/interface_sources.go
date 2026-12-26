package agentbridge

import (
	"bytes"
	"fmt"
	"path"

	"go.akarpov.ru/aego/app/agent"
)

var _ agent.InterfaceHost = (*Bridge)(nil)

type sourceUndo struct{ path, version string }

func (b *Bridge) interfaceTarget(rel string) (documentTarget, error) {
	t := documentTarget{path: rel}
	if b.ctx.Docs == nil || (path.Ext(rel) != ".aeui" && path.Ext(rel) != ".aeloc" && path.Ext(rel) != ".aedialogue" && path.Ext(rel) != ".aesequence") {
		return t, fmt.Errorf("invalid interface document %s", rel)
	}
	for _, d := range b.ctx.Docs.AssetDocuments() {
		if d.Path != rel {
			continue
		}
		t.asset = d
		if d.Source == nil || d.Source.Conflict || d.Binding.PreviewRevision == nil || d.Binding.PreviewSource == nil {
			return t, fmt.Errorf("%s has a conflict or no editable source", rel)
		}
		return t, nil
	}
	if b.ctx.Docs.Script(rel) != nil {
		return t, fmt.Errorf("open %s in its asset editor to resolve the source buffer", rel)
	}
	return t, nil
}

func (b *Bridge) InterfaceSource(rel string) ([]byte, string, bool, bool, error) {
	t, err := b.interfaceTarget(rel)
	if err != nil || t.asset == nil {
		return nil, "", false, false, err
	}
	return bytes.Clone(t.asset.Binding.PreviewSource()), t.revision(), true, t.asset.Dirty(), nil
}

func (b *Bridge) editInterface(rel, version string) (documentTarget, error) {
	t, err := b.interfaceTarget(rel)
	if err != nil {
		return t, err
	}
	if t.asset == nil || t.asset.Binding.ApplySource == nil || t.asset.Source.ReadOnly || b.ctx.Docs.InPlay() || version != t.revision() {
		return t, fmt.Errorf("cannot edit stale or read-only document %s", rel)
	}
	return t, nil
}

func (b *Bridge) ApplyInterface(rel, version string, source []byte) error {
	t, err := b.editInterface(rel, version)
	if err != nil {
		return err
	}
	if err = t.asset.Binding.ApplySource(t.asset.Binding.PreviewRevision(), source); err != nil {
		return err
	}
	if current := t.revision(); current != version {
		b.last = &undoRef{source: &sourceUndo{path: rel, version: current}}
	}
	return nil
}

func (b *Bridge) SaveInterface(rel, version string) error {
	t, err := b.editInterface(rel, version)
	if err != nil {
		return err
	}
	if !t.available("save") {
		return nil
	}
	return b.applyDocumentOperation(t, "save")
}
