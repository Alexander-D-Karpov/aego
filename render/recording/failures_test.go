//go:build !js

package recording

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
	"testing"
	"time"

	"go.akarpov.ru/aego/vfs/osfs"
)

type limitedTake struct {
	io.WriteSeeker
	left int
}

func (w *limitedTake) Write(b []byte) (int, error) {
	if len(b) > w.left {
		return 0, syscall.ENOSPC
	}
	n, err := w.WriteSeeker.Write(b)
	w.left -= n
	return n, err
}

func TestRecordingAbort(t *testing.T) {
	data, err := os.ReadFile("testdata/failures.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string
		Cancel bool
		Bytes  int
	}
	if err = json.Unmarshal(data, &cases); err != nil || len(cases) != 2 {
		t.Fatal(cases, err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			dir := t.TempDir()
			feed := &tone{}
			dest := func(ctx context.Context, encode func(io.WriteSeeker) error) error {
				return osfs.PublishFile(ctx, dir+"/clip.mkv", func(f *os.File) error {
					if tc.Cancel {
						return encode(f)
					}
					return encode(&limitedTake{f, tc.Bytes})
				})
			}
			r, err := start(t.Context(), dest, preset(), feed, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Cancel()
			want := error(syscall.ENOSPC)
			if err = r.Capture(0, paint); err != nil && !errors.Is(err, ErrStopped) {
				t.Fatal(err)
			}
			if tc.Cancel {
				want = context.Canceled
				r.Cancel()
			} else {
				_ = r.Stop(time.Second)
			}
			st := wait(t, r)
			if !errors.Is(st.Err, want) || !feed.stopped.Load() {
				t.Fatal(st)
			}
			items, err := os.ReadDir(dir)
			if err != nil || len(items) != 0 {
				t.Fatal(items, err)
			}
			if !tc.Cancel {
				t.Log("ENOSPC reported, feed stopped, no partial output")
			}
		})
	}
}
