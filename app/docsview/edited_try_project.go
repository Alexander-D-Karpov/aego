//go:build aego_editor

package docsview

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"strings"

	"go.akarpov.ru/aego/app/docsview/tryzip"
)

// EditedTryProject updates the entry scene of a verified source download.
func EditedTryProject(archive []byte, digest, entry, document string) ([]byte, error) {
	if len(archive) > tryzip.MaxSize || len(archive) < 22 || len(document) == 0 || len(document) > 32<<20 || len(entry) > 65535 || !fs.ValidPath(entry) || !strings.HasSuffix(entry, ".aescene") {
		return nil, errors.New("invalid example package or scene")
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("source package differs from this page")
	}
	z, err := tryzip.Open(archive)
	if err != nil {
		return nil, err
	}
	return z.Replace(map[string][]byte{entry: []byte(document)})
}
