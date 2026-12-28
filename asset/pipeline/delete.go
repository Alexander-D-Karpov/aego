package pipeline

import (
	"crypto/sha256"
	"fmt"
	"os"

	"go.akarpov.ru/aego/core/ids"
)

// DeletionSources captures the files and sidecars as one reversible source transaction.
func (p *Pipeline) DeletionSources(list []ids.AssetID) ([]SourceEdit, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(list) == 0 || len(list) > maxJournalEdits/2 {
		return nil, fmt.Errorf("expected 1 to %d assets to delete", maxJournalEdits/2)
	}
	root, err := os.OpenRoot(p.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	seen := make(map[ids.AssetID]bool, len(list))
	edits := make([]SourceEdit, 0, len(list)*2)
	var size int64
	for _, id := range list {
		r := p.byID[id]
		if r == nil || seen[id] {
			return nil, fmt.Errorf("unknown or duplicate asset %s", id)
		}
		seen[id] = true
		if err := p.checkMetadataSnapshot(r); err != nil {
			return nil, err
		}
		for _, name := range []string{r.path, r.path + MetaSuffix} {
			data, err := p.sourceBytes(root, name)
			if err != nil {
				return nil, err
			}
			if data == nil || name != r.path && sha256.Sum256(data) != r.metaHash {
				return nil, fmt.Errorf("%s is missing or has changed since import", name)
			}
			size += int64(len(data))
			if size > maxImporterSourceBytes {
				return nil, fmt.Errorf("deletion exceeds the %d byte undo budget", maxImporterSourceBytes)
			}
			edits = append(edits, SourceEdit{Path: name, Before: data})
		}
	}
	return edits, nil
}
