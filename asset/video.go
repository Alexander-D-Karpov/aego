package asset

import (
	"context"
	"io"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/matroska"
)

// VideoSource can be opened on a worker after the owner resolves it on the world thread.
type VideoSource interface {
	Size() int64
	Poster(context.Context) ([]byte, error)
	Open(context.Context) (*matroska.Clip, io.Closer, error)
}

type VideoResolver interface {
	Video(ids.AssetID) (VideoSource, error)
}
