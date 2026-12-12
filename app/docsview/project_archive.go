//go:build aego_editor && !js

package docsview

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"strings"
)

// EditedProject copies a documentation build's source package and replaces
// its entry scene with the Inspector document captured at download time.
func EditedProject(archive []byte, digest, entry, document string) ([]byte, error) {
	if len(archive) > 64<<20 || len(document) == 0 || len(document) > 32<<20 || !fs.ValidPath(entry) || !strings.HasSuffix(entry, ".aescene") {
		return nil, errors.New("invalid example package or scene")
	}
	sum := sha256.Sum256(archive)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("source package differs from this page")
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	replaced := false
	for _, file := range reader.File {
		if file.Name != entry {
			if err := writer.Copy(file); err != nil {
				return nil, err
			}
			continue
		}
		if replaced {
			return nil, errors.New("duplicate entry scene")
		}
		replaced = true
		w, err := writer.CreateHeader(&zip.FileHeader{Name: entry, Method: zip.Store})
		if err != nil {
			return nil, err
		}
		if _, err = w.Write([]byte(document)); err != nil {
			return nil, err
		}
	}
	if !replaced {
		return nil, errors.New("source package is missing its entry scene")
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
