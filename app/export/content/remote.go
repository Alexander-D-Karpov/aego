package content

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.akarpov.ru/aego/runtime/bundle"
)

const rangeLimit = 2 << 20

type remote struct {
	base           *url.URL
	client         http.Client
	manifest       []byte
	etag, fullName string
	full           []byte
}

var errChanged = errors.New("content representation changed")

// Fetch uses a pinned revision from a trusted release, never a revision chosen by the server.
func Fetch(ctx context.Context, location, store, want string, quota int64) (Result, error) {
	if !validDigest(want) || quota <= 0 {
		return Result{}, errors.New("expected a revision and a positive quota")
	}
	r, err := newRemote(location)
	if err != nil {
		return Result{}, err
	}
	next, err := r.catalog(ctx, want)
	if err != nil {
		return Result{}, err
	}
	out, err := stage(ctx, store, want, quota, next, r.block)
	if errors.Is(err, errChanged) {
		if _, check := r.catalog(ctx, want); check != nil {
			return out, check
		}
	}
	return out, err
}

func newRemote(location string) (*remote, error) {
	u, err := url.Parse(location)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("expected a data directory URL without credentials, query or fragment")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip.IsLoopback()) {
		return nil, errors.New("content requires HTTPS outside loopback")
	}
	return &remote{base: u, client: http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (r *remote) catalog(ctx context.Context, want string) (*Catalog, error) {
	raw, err := r.get(ctx, CatalogFile, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	manifest, err := r.get(ctx, bundle.ManifestFile, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	next, err := decodeCatalog(raw, manifest)
	if err != nil {
		return nil, errors.New("invalid remote catalog or manifest")
	}
	if next.Revision != want {
		return nil, errors.New("remote catalog differs from requested revision")
	}
	r.manifest = manifest
	return next, nil
}

func (r *remote) block(ctx context.Context, obj Object, b Block, w io.Writer, _ []byte) error {
	if obj.Path == bundle.ManifestFile {
		_, err := w.Write(r.manifest)
		return err
	}
	if obj.Path != r.fullName {
		r.etag, r.fullName, r.full = "", obj.Path, nil
	}
	for pos, end := b.Offset, b.Offset+b.Size; pos < end; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(int64(rangeLimit), end-pos)
		var buf []byte
		if r.full == nil {
			raw, err := r.get(ctx, obj.Path, pos, n, obj.Size)
			if err != nil {
				return err
			}
			if int64(len(raw)) == obj.Size {
				if digest(raw) != obj.Hash {
					return errors.New("invalid complete archive")
				}
				r.full = raw
			} else {
				buf = raw
			}
		}
		if r.full != nil {
			buf = r.full[pos : pos+n]
		}
		if _, err := w.Write(buf); err != nil {
			return err
		}
		pos += n
	}
	return nil
}

func retryDelay(value string) time.Duration {
	if n, err := strconv.ParseUint(value, 10, 31); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(t))
	}
	return 0
}

func (r *remote) get(ctx context.Context, name string, off, n, total int64) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base.JoinPath(name).String(), nil)
		if err != nil {
			return nil, errors.New("invalid content request")
		}
		req.Header.Set("Accept-Encoding", "identity")
		if total > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
			if r.etag != "" && !strings.HasPrefix(r.etag, "W/") {
				req.Header.Set("If-Range", r.etag)
			}
		} else {
			req.Header.Set("Cache-Control", "no-cache")
		}
		body, retry, delay, err := r.request(req, off, n, total)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			return body, nil
		}
		if !retry || attempt >= 2 || delay > 5*time.Second {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(max(delay, time.Duration(100<<attempt)*time.Millisecond)):
		}
	}
}

func (r *remote) request(req *http.Request, off, n, total int64) ([]byte, bool, time.Duration, error) {
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, true, 0, errors.New("content request failed or timed out")
	}
	defer resp.Body.Close()
	h := resp.Header
	code := resp.StatusCode
	if code == http.StatusRequestedRangeNotSatisfiable || code == http.StatusPreconditionFailed {
		return nil, false, 0, errChanged
	}
	if code != http.StatusOK && code != http.StatusPartialContent {
		retry := code == 304 || code == 408 || code == 429 || code >= 500
		return nil, retry, retryDelay(h.Get("Retry-After")), fmt.Errorf("HTTP %d", code)
	}
	if coding := h.Get("Content-Encoding"); resp.Uncompressed || coding != "" && !strings.EqualFold(coding, "identity") {
		return nil, false, 0, errors.New("content must use identity encoding")
	}
	limit := int64(bundle.MaxManifestBytes)
	if code == 206 {
		if total == 0 || h.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, total) {
			return nil, false, 0, errors.New("inconsistent Content-Range")
		}
		limit = n
	} else if h.Get("Content-Range") != "" {
		return nil, false, 0, errors.New("unexpected Content-Range")
	} else if total > 0 {
		if total > rangeLimit {
			return nil, false, 0, errors.New("server must support ranges for archives larger than 2 MiB")
		}
		limit = total
	}
	if resp.ContentLength > limit || total > 0 && resp.ContentLength >= 0 && resp.ContentLength != limit {
		return nil, false, 0, errors.New("content length mismatch")
	}
	if total > 0 {
		tag := h.Get("ETag")
		if r.etag != "" && r.etag != tag {
			return nil, false, 0, errChanged
		}
		r.etag = tag
	}
	var buf bytes.Buffer
	_, err = io.Copy(&buf, io.LimitReader(resp.Body, limit+1))
	if err != nil || total > 0 && int64(buf.Len()) < limit {
		return nil, true, 0, errors.New("interrupted content transfer")
	}
	if int64(buf.Len()) > limit {
		return nil, false, 0, errors.New("content exceeds requested size")
	}
	return buf.Bytes(), false, 0, nil
}
