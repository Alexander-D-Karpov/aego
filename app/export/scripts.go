package export

import (
	"fmt"
	"io/fs"
	"strings"

	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bytecode"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
)

// Scene loading must see the same project script descriptors as the player. Read the frozen prepared bytecode, never an editor workspace or current source.
func publishScriptSchemas(s *Snapshot, reg *schema.Registry, surface abi.Surface) ([]*bytecode.Module, error) {
	l := loader.New(nil, nil, nil)
	if err := l.Mount(s.idx, s.files); err != nil {
		return nil, err
	}
	blobs, err := l.Scripts()
	if err != nil {
		return nil, err
	}
	mods, err := scriptruntime.DecodeAll(blobs)
	if err != nil {
		return nil, err
	}
	return mods, scriptruntime.Publish(reg, mods, surface)
}

func checkReleaseScript(raw []byte) error {
	m, err := bytecode.Decode(raw)
	if err != nil {
		return err
	}
	for _, f := range m.Functions {
		if f.File != "" && (!fs.ValidPath(f.File) || strings.ContainsAny(f.File, ":\\")) {
			return fmt.Errorf("non-portable source reference in %s", f.Name)
		}
	}
	return nil
}
