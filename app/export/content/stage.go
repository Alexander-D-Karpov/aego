package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/vfs/osfs"
)

// Stage reconstructs one revision, keeping the current selection stable until a separate confirmation.
func Stage(ctx context.Context, dir, store, want string, quota int64) (Result, error) {
	next, err := ReadCatalog(dir)
	if err != nil {
		return Result{}, err
	}
	src, err := os.OpenRoot(dir)
	if err != nil {
		return Result{}, err
	}
	defer src.Close()
	return stage(ctx, store, want, quota, next, func(ctx context.Context, obj Object, b Block, w io.Writer, buf []byte) error {
		return copyLocal(ctx, src, obj.Path, b, w, buf)
	}, nil)
}

type observer func(Phase, int64, int64)

func (observe observer) report(phase Phase, out *Result, next *Catalog) {
	if observe != nil {
		observe(phase, out.Transferred+out.Reused+out.Resumed, next.Bytes)
	}
}

type readBlock func(context.Context, Object, Block, io.Writer, []byte) error

func copyLocal(ctx context.Context, src *os.Root, name string, b Block, w io.Writer, buf []byte) error {
	in, err := regular(src, name)
	if err != nil {
		return err
	}
	defer in.Close()
	return copyRange(ctx, w, in, b.Offset, b.Size, buf)
}

func stage(ctx context.Context, store, want string, quota int64, next *Catalog, src readBlock, observe observer) (Result, error) {
	var result Result
	if !validDigest(want) || next.Revision != want {
		return result, errors.New("source differs from the requested content revision")
	}
	if quota <= 0 || quota < next.Bytes {
		return result, errors.New("content quota too small")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	r, release, err := lock(store, true)
	if err != nil {
		return result, err
	}
	defer release()
	s, err := selection(r)
	if err != nil {
		return result, err
	}
	result.Selection = s
	if s.Trial != "" && s.Trial != want {
		return result, errors.New("confirm or discard the current trial first")
	}
	prev, err := checked(ctx, store, s.Current)
	if err != nil {
		return result, err
	}
	if result.Plan, err = Compare(prev, next); err != nil {
		return result, err
	}
	if result.Plan.Peak, err = used(r, quota); err != nil {
		return result, err
	}
	result.Directory = filepath.Join(store, want)
	if _, err = r.Lstat(want); err == nil {
		observe.report(Verifying, &result, next)
		if _, err = checked(ctx, store, want); err != nil {
			return result, err
		}
		result.Resumed = next.Bytes
		observe.report(Verifying, &result, next)
	} else if os.IsNotExist(err) {
		tmp := want + ".part"
		if err = reserve(r, tmp, next, quota, &result.Plan.Peak); err != nil {
			return result, err
		}
		observe.report(Downloading, &result, next)
		if err = result.transfer(ctx, src, r, tmp, prev, next, observe); err != nil {
			return result, err
		}
		observe.report(Verifying, &result, next)
		if _, err = checkedCandidate(ctx, filepath.Join(store, tmp), want); err != nil {
			return result, err
		}
		if err = ctx.Err(); err != nil {
			return result, err
		}
		if err = r.Rename(tmp, want); err != nil {
			return result, err
		}
		if err = syncDir(r); err != nil {
			return result, err
		}
	} else {
		return result, err
	}
	if s.Current == want || s.Trial == want {
		return result, nil
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	s.Trial = want
	if err = publish(ctx, r, s); err != nil {
		return result, err
	}
	result.Selection = s
	return result, nil
}

func reserve(r *os.Root, tmp string, next *Catalog, quota int64, peak *int64) error {
	size := next.Bytes
	st, err := r.Lstat(tmp)
	exists := err == nil
	if exists {
		if !st.IsDir() {
			return errors.New("invalid content staging directory")
		}
		d, err := r.OpenRoot(tmp)
		if err != nil {
			return err
		}
		defer d.Close()
		n, err := dataBytes(d, quota, next)
		if err != nil {
			return err
		}
		size -= n
	} else if !os.IsNotExist(err) {
		return err
	}
	if size < 0 || size > quota-*peak {
		return errors.New("insufficient content quota including retained revisions")
	}
	*peak += size
	if exists {
		return nil
	}
	return r.Mkdir(tmp, 0700)
}

func (out *Result) transfer(ctx context.Context, src readBlock, r *os.Root, tmp string, prev, next *Catalog, observe observer) error {
	stage, err := r.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer stage.Close()
	var base *os.Root
	if prev != nil {
		base, err = r.OpenRoot(prev.Revision)
		if err != nil {
			return err
		}
		defer base.Close()
	}
	index := sources(prev)
	buf := make([]byte, 128<<10)
	for _, obj := range next.Files {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = out.reconstruct(ctx, stage, base, src, obj, index, buf, func() {
			observe.report(Downloading, out, next)
			trace(ctx, Checkpoint{Step: BlockVerified, Revision: next.Revision, Verified: out.Transferred + out.Resumed + out.Reused, Total: next.Bytes})
		}); err != nil {
			return fmt.Errorf("%s: %w", obj.Path, err)
		}
	}
	return syncDir(stage)
}

func (out *Result) reconstruct(ctx context.Context, stage, base *os.Root, src readBlock, obj Object, index map[string]origin, buf []byte, report func()) error {
	var length int64
	flags := os.O_RDWR
	if st, err := stage.Lstat(obj.Path); err == nil {
		if !st.Mode().IsRegular() || st.Size() > obj.Size {
			return errors.New("invalid partial object")
		}
		length = st.Size()
	} else if os.IsNotExist(err) {
		flags |= os.O_CREATE | os.O_EXCL
	} else if err != nil {
		return err
	}
	f, err := stage.OpenFile(obj.Path, flags, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != length || !osfs.SingleLink(f) {
		return errors.New("partial object changed or has multiple links")
	}
	for _, b := range obj.Blocks {
		if err = ctx.Err(); err != nil {
			return err
		}
		if length >= b.Offset+b.Size {
			h := sha256.New()
			if err = copyRange(ctx, h, f, b.Offset, b.Size, buf); err != nil {
				return err
			}
			if hex.EncodeToString(h.Sum(nil)) == b.Hash {
				out.Resumed += b.Size
				report()
				continue
			}
		}
		if _, err = f.Seek(b.Offset, io.SeekStart); err != nil {
			return err
		}
		h := sha256.New()
		w := io.MultiWriter(f, h)
		counter := &out.Transferred
		if old, ok := index[b.Hash]; ok && old.block.Size == b.Size {
			counter = &out.Reused
			err = copyLocal(ctx, base, old.name, old.block, w, buf)
		} else {
			err = src(ctx, obj, b, w, buf)
		}
		if err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != b.Hash {
			return errors.New("transfer block checksum mismatch")
		}
		*counter += b.Size
		report()
	}
	return f.Sync()
}
