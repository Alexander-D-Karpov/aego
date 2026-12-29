package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"go.akarpov.ru/aego/vfs/osfs"
)

const (
	pointer            = "selection.json"
	guard              = "aego-content-v1.lock"
	DefaultQuota int64 = 12 << 30
)

type Selection struct {
	Current  string `json:"current,omitempty"`
	Previous string `json:"previous,omitempty"`
	Trial    string `json:"trial,omitempty"`
}

type Result struct {
	Selection
	Plan        Plan   `json:"plan"`
	Transferred int64  `json:"transferredBytes"`
	Received    int64  `json:"receivedBytes,omitempty"`
	Reused      int64  `json:"reusedBytes"`
	Resumed     int64  `json:"resumedBytes"`
	Directory   string `json:"directory"`
}

func Status(dir string) (Selection, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return Selection{}, err
	}
	defer r.Close()
	return selection(r)
}

func selection(r *os.Root) (Selection, error) {
	var s Selection
	b, err := read(r, pointer, 1024)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(b, &s); err != nil {
		return Selection{}, err
	}
	for _, id := range []string{s.Current, s.Previous, s.Trial} {
		if id != "" && !validDigest(id) {
			return Selection{}, errors.New("invalid game revision")
		}
	}
	if s.Current == "" && s.Previous != "" || s.Trial != "" && s.Trial == s.Current {
		return Selection{}, errors.New("invalid content selection")
	}
	return s, nil
}

func lock(dir string, init bool) (*os.Root, func(), error) {
	created := false
	if init {
		if err := os.Mkdir(dir, 0700); err == nil {
			created = true
		} else if !os.IsExist(err) {
			return nil, nil, err
		}
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil, nil, errors.New("expected a content store directory")
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	if !created {
		st, err := r.Lstat(guard)
		if init && os.IsNotExist(err) && only(r) {
			created = true
		} else if err != nil || !st.Mode().IsRegular() {
			r.Close()
			return nil, nil, errors.New("not an Aego content store")
		}
	}
	flags := os.O_RDWR
	if created {
		flags |= os.O_CREATE | os.O_EXCL
	}
	g, err := r.OpenFile(guard, flags, 0600)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	if err = osfs.LockExclusive(g); err != nil {
		g.Close()
		r.Close()
		return nil, nil, errors.New("another process is updating this store")
	}
	done := func() { osfs.Unlock(g); g.Close(); r.Close() }
	if _, e := r.Lstat(pointer); init && os.IsNotExist(e) && only(r, guard, pointer+".next") {
		if err = publish(context.Background(), r, Selection{}); err != nil {
			done()
			return nil, nil, err
		}
	}
	return r, done, nil
}

// Only empty stores or interrupted initializations can acquire an empty selection.
func only(r *os.Root, allowed ...string) bool {
	f, err := r.Open(".")
	if err != nil {
		return false
	}
	defer f.Close()
	entries, err := f.ReadDir(len(allowed) + 1)
	if err != nil && err != io.EOF {
		return false
	}
	for _, e := range entries {
		if !slices.Contains(allowed, e.Name()) || !e.Type().IsRegular() {
			return false
		}
	}
	return true
}

func syncDir(r *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := r.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func publish(ctx context.Context, r *os.Root, s Selection) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	const temp = pointer + ".next"
	if st, err := r.Lstat(temp); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("invalid selection staging file")
		}
		if err = r.Remove(temp); err != nil {
			return err
		}
	}
	f, err := r.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	target := s.Current
	if s.Trial != "" {
		target = s.Trial
	}
	trace(ctx, Checkpoint{Step: Committing, Revision: target})
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = r.Rename(temp, pointer); err != nil {
		return err
	}
	if err = syncDir(r); err != nil {
		return err
	}
	trace(ctx, Checkpoint{Step: Committed, Revision: target})
	return nil
}

func checked(ctx context.Context, store, id string) (*Catalog, error) {
	if id == "" {
		return nil, nil
	}
	return checkedCandidate(ctx, filepath.Join(store, id), id)
}
func checkedCandidate(ctx context.Context, dir, id string) (*Catalog, error) {
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || !validDigest(id) {
		return nil, errors.New("missing installed game revision")
	}
	c, err := Verify(ctx, dir)
	if err != nil {
		return nil, err
	}
	if c.Revision != id {
		return nil, errors.New("installed revision has changed")
	}
	return c, nil
}

// Select requires the revision that the caller tested. Preparing another build invalidates stale confirmations.
func Select(ctx context.Context, store, id string, rollback bool) (Selection, error) {
	r, release, err := lock(store, false)
	if err != nil {
		return Selection{}, err
	}
	defer release()
	s, err := selection(r)
	if err != nil {
		return Selection{}, err
	}
	if !validDigest(id) {
		return Selection{}, errors.New("missing revision")
	}
	switch {
	case rollback && s.Trial == id:
		s.Trial = ""
	case rollback && s.Trial == "" && s.Current == id && s.Previous != "":
		s.Current, s.Previous = s.Previous, s.Current
	case !rollback && s.Trial == id:
		s.Current, s.Previous, s.Trial = s.Trial, s.Current, ""
	default:
		return Selection{}, errors.New("selection changed or rollback unavailable")
	}
	if _, err = checked(ctx, store, s.Current); err != nil {
		return Selection{}, err
	}
	if err = ctx.Err(); err != nil {
		return Selection{}, err
	}
	return s, publish(ctx, r, s)
}

func used(r *os.Root, budget int64) (int64, error) {
	dir, err := r.Open(".")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	dirs, err := dir.ReadDir(256)
	if err != nil && err != io.EOF {
		return 0, err
	}
	if len(dirs) >= 256 {
		return 0, errors.New("too many items in content store")
	}
	var total int64
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		child, err := r.OpenRoot(d.Name())
		if err != nil {
			return 0, err
		}
		size, err := dataBytes(child, budget-total, nil)
		child.Close()
		if err != nil {
			return 0, err
		}
		total += size
	}
	return total, nil
}
func dataBytes(r *os.Root, budget int64, expected *Catalog) (int64, error) {
	f, err := r.Open(".")
	if err != nil {
		return 0, err
	}
	entries, err := f.ReadDir(70)
	f.Close()
	if err != nil && err != io.EOF {
		return 0, err
	}
	if len(entries) >= 70 {
		return 0, errors.New("unexpected files in content store")
	}
	var total int64
	limits := make(map[string]int64)
	if expected != nil {
		for _, obj := range expected.Files {
			limits[obj.Path] = obj.Size
		}
	}
	for _, e := range entries {
		st, err := r.Lstat(e.Name())
		if err != nil {
			return 0, err
		}
		if expected != nil {
			limit, ok := limits[e.Name()]
			if !ok || st.Size() > limit {
				return 0, fmt.Errorf("unexpected or oversized partial object %s", e.Name())
			}
		}
		if !st.Mode().IsRegular() || st.Size() > budget-total {
			return 0, fmt.Errorf("invalid file or content quota exceeded in %s", e.Name())
		}
		total += st.Size()
	}
	return total, nil
}
