package agentbridge

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/app/agent"
)

func keepShots(root, tmp string, shots []agent.Shot) error {
	src, e := os.OpenRoot(tmp)
	if e != nil {
		return e
	}
	defer src.Close()
	out, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer out.Close()
	for i := range shots {
		s := &shots[i]
		if s.Path == "" {
			continue
		}
		if !fs.ValidPath(s.Path) || !strings.HasPrefix(s.Path, ".aego/cache/runs/") {
			return errors.New("invalid shot path")
		}
		f, e := src.Open(filepath.FromSlash(s.Path))
		if e != nil {
			return e
		}
		rel := filepath.Join(".aego", "cache", "runs", filepath.Base(tmp)+"-"+filepath.Base(s.Path))
		if e = out.MkdirAll(filepath.Dir(rel), 0700); e != nil {
			f.Close()
			return e
		}
		to, e := out.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			f.Close()
			return e
		}
		_, err := io.Copy(to, f)
		f.Close()
		closeErr := to.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		s.Path = filepath.ToSlash(rel)
	}
	return nil
}
