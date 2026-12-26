package loader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/vfs"
)

// VideoSource is a read-only snapshot of a mounted clip. Workers never consult mutable loader maps.
type VideoSource struct {
	files         vfs.FS
	index, poster asset.Artifact
	pages         []asset.Artifact
	size          int64
}

func (l *Loader) Video(id ids.AssetID) (asset.VideoSource, error) {
	e, ok := l.entry(id)
	if !ok || e.Kind != asset.ArtVideo || l.files == nil {
		return nil, errors.New("video: source unavailable")
	}
	v := &VideoSource{files: l.files}
	for _, a := range e.Artifacts {
		if a.Size <= 0 || a.Path == "" || len(a.Hash) != 16 {
			return nil, errors.New("video: invalid artifact identity")
		}
		switch a.Kind {
		case asset.ArtVideo:
			if v.index.Path != "" || a.Size > matroska.MaxClipBytes {
				return nil, errors.New("video: invalid seek table")
			}
			v.index = a
		case asset.ArtVideoPoster:
			if v.poster.Path != "" || a.Size > 1<<20 {
				return nil, errors.New("video: invalid poster")
			}
			v.poster = a
		case asset.ArtVideoPage:
			if v.size%matroska.PageBytes != 0 || a.Size > matroska.PageBytes || v.size+a.Size > matroska.MaxSourceBytes {
				return nil, errors.New("video: invalid page size")
			}
			v.size += a.Size
			v.pages = append(v.pages, a)
		default:
			return nil, errors.New("video: unexpected artifact")
		}
	}
	if v.index.Path == "" || v.poster.Path == "" || v.size == 0 {
		return nil, errors.New("video: incomplete clip")
	}
	return v, nil
}

func (v *VideoSource) Size() int64                                { return v.size }
func (v *VideoSource) Poster(ctx context.Context) ([]byte, error) { return v.read(ctx, v.poster) }
func (v *VideoSource) read(ctx context.Context, a asset.Artifact) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := vfs.OpenContext(ctx, v.files, a.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if f.Size() != a.Size {
		return nil, io.ErrUnexpectedEOF
	}
	b := make([]byte, int(a.Size))
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:8]) != a.Hash {
		return nil, errors.New("video: artifact changed during playback")
	}
	return b, nil
}

// Open reads only the seek table. Closing the returned reader cancels further fetches.
func (v *VideoSource) Open(ctx context.Context) (*matroska.Clip, io.Closer, error) {
	raw, err := v.read(ctx, v.index)
	if err != nil {
		return nil, nil, err
	}
	reader, err := matroska.NewPages(ctx, v.size, func(ctx context.Context, i int) ([]byte, error) {
		return v.read(ctx, v.pages[i])
	})
	if err != nil {
		return nil, nil, err
	}
	clip, err := matroska.OpenClip(raw, reader, v.size)
	if err != nil {
		reader.Close()
		return nil, nil, err
	}
	return clip, reader, nil
}
