package export

import (
	"bytes"
	"fmt"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/workspace"
)

// The imported bytecode is authoritative. Accept symbols only for an identical program.
func (j *job) prepareDebug(mods []*bytecode.Module) error {
	j.debugScripts = nil
	if len(mods) == 0 {
		return nil
	}
	if err := j.ctx().Err(); err != nil {
		return err
	}
	man, err := projects.LoadManifest(j.p, "")
	if err != nil {
		return err
	}
	tab, err := man.Table()
	if err != nil {
		return err
	}
	ws, err := workspace.Open(workspace.Config{Root: j.p.Root, Module: j.p.Module, Bindings: tab, Docs: man, Debug: true})
	if err != nil {
		return err
	}
	gen, _ := ws.Build()
	if len(gen.Failed) > 0 || len(mods) != len(gen.Modules) {
		return fmt.Errorf("script set changed before debug export. Reimport scripts")
	}
	images := make(map[string][]byte, len(mods))
	for _, mod := range mods {
		if err := j.ctx().Err(); err != nil {
			return err
		}
		m := gen.Modules[mod.Package]
		if m == nil || !bytes.Equal(bytecode.Encode(mod), bytecode.Encode(m)) {
			return fmt.Errorf("cannot match debug map for %s to prepared scripts. Reimport scripts", mod.Package)
		}
		raw, err := bytecode.EncodeDebug(m)
		if err != nil {
			return fmt.Errorf("%s: %w", mod.Package, err)
		}
		if _, err = bytecode.DecodeDebug(raw); err != nil {
			return fmt.Errorf("%s: %w", mod.Package, err)
		}
		images[mod.Package] = raw
	}
	j.debugScripts = images
	return nil
}
