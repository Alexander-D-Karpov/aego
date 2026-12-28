package player

import (
	"sort"

	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/script/bytecode"
)

func Scripts(l *loader.Loader) ([]*bytecode.Module, error) {
	return decodeScripts(l, bytecode.Decode)
}

func loadScripts(l *loader.Loader, profile string, step bool) ([]*bytecode.Module, error) {
	decode, err := scriptDecoder(profile, step)
	if err != nil {
		return nil, err
	}
	return decodeScripts(l, decode)
}

type decoder func([]byte) (*bytecode.Module, error)

func decodeScripts(l *loader.Loader, decode decoder) ([]*bytecode.Module, error) {
	blobs, err := l.Scripts()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(blobs))
	for n := range blobs {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]*bytecode.Module, 0, len(names))
	for _, n := range names {
		m, err := decode(blobs[n])
		if err != nil {
			return nil, errs.Wrap(err, errs.AssetBadArtifact, "script package cannot be decoded").With(log.F("package", n))
		}
		out = append(out, m)
	}
	return out, nil
}
