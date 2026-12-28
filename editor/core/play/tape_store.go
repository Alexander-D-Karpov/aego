package play

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
)

const tapeDirectory = ".aego/recordings"
const maxPrivateTapes = 256

func (c *Controller) tapeDirectory(create bool) (*os.Root, error) {
	if c.ctx.Project == nil {
		return nil, errTape
	}
	root, err := os.OpenRoot(c.ctx.Project.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, dir := range []string{".aego", tapeDirectory} {
		if create {
			if err := root.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		info, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errTape
		}
	}
	return root.OpenRoot(tapeDirectory)
}

func tapeName(sum [32]byte) string { return fmt.Sprintf("%x.aeplay", sum) }
func validTapeName(name string) bool {
	id, ok := strings.CutSuffix(name, ".aeplay")
	return ok && len(id) == 64 && strings.Trim(id, "abcdef0123456789") == ""
}

func (c *Controller) PrivateTapes() ([]context.PlayTape, error) {
	root, err := c.tapeDirectory(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(1025)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 1024 {
		return nil, errors.New("too many entries in .aego/recordings")
	}
	var out []context.PlayTape
	for _, entry := range entries {
		name := entry.Name()
		if !validTapeName(name) {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxTapeBytes {
			continue
		}
		out = append(out, context.PlayTape{Name: name, Bytes: info.Size(), Saved: info.ModTime().Format(time.DateTime)})
	}
	slices.SortFunc(out, func(a, b context.PlayTape) int {
		if a.Saved == b.Saved {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(b.Saved, a.Saved)
	})
	return out, nil
}

func readTape(root *os.Root, name string) ([]byte, error) {
	if !validTapeName(name) {
		return nil, errTape
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxTapeBytes {
		return nil, errTape
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, errTape
	}
	b, err := io.ReadAll(io.LimitReader(f, maxTapeBytes+1))
	if err != nil || len(b) > maxTapeBytes || tapeName(sha256.Sum256(b)) != name {
		return nil, errTape
	}
	return b, nil
}

func (c *Controller) SavePrivateTape() error {
	b, err := c.SaveTape()
	if err != nil {
		return err
	}
	root, err := c.tapeDirectory(true)
	if err != nil {
		return err
	}
	defer root.Close()
	sum := sha256.Sum256(b)
	name := tapeName(sum)
	if _, err = readTape(root, name); errors.Is(err, fs.ErrNotExist) {
		list, err := c.PrivateTapes()
		if err != nil {
			return err
		}
		if len(list) >= maxPrivateTapes {
			return errors.New("move older .aeplay recordings out of .aego/recordings")
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return errors.Join(err, root.Remove(name))
		}
	} else if err != nil {
		return err
	}
	c.hist.saved, c.hist.savedFrame = sum, c.cursor
	c.ctx.Notify(context.LevelInfo, i18n.Note("editor.play.tape_saved", "Saved private recording to {path}", i18n.Str("path", tapeDirectory+"/"+name)))
	return nil
}

// SavedRecording links only an explicitly saved checkpoint on the current branch.
func (c *Controller) SavedRecording() [32]byte {
	h := c.hist
	if h == nil || c.opening != nil || h.savedFrame > c.cursor || h.savedFrame > h.usable() {
		return [32]byte{}
	}
	return h.saved
}

func (c *Controller) OpenPrivateTape(name string) error {
	if !c.CanOpenTape() {
		return errors.New("stop Play before opening a recording")
	}
	b, err := c.privateTape(name)
	if err != nil {
		return err
	}
	if err := c.beginTape(b); err != nil {
		return err
	}
	c.hist.saved, c.hist.savedFrame = sha256.Sum256(b), len(c.hist.frames)
	return nil
}

func (c *Controller) privateTape(name string) ([]byte, error) {
	root, err := c.tapeDirectory(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readTape(root, name)
}
