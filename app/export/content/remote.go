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
	received       int64
	etag, fullName string
	full           []byte
}

var errChanged = errors.New("content representation changed")

// Fetch uses a pinned revision from a trusted release, never a revision chosen by the server.
func Fetch(ctx context.Context, location, store, want string, quota int64) (Result, error) {
	return fetch(ctx, location, store, want, quota, nil)
}

func fetch(ctx context.Context, location, store, want string, quota int64, observe observer) (out Result, err error) {
	if !validDigest(want) || quota <= 0 {
		return Result{}, errors.New("expected a revision and a positive quota")
	}
	r, err := newRemote(location)
	if err != nil {
		return Result{}, err
	}
	defer func() { out.Received = r.received }()
	next, err := r.catalog(ctx, store, want)
	if err != nil {
		return Result{}, err
	}
	out, err = stage(ctx, store, want, quota, next, r.block, observe)
	if errors.Is(err, errChanged) {
		if _, check := r.catalog(ctx, "", want); check != nil {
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

// A partial install can already contain the exact manifest, even after an interrupted first download.
func cachedManifest(store, want string, catalog []byte) []byte {
	if store == "" {
		return nil
	}
	root, release, err := lock(store, false)
	if err != nil {
		return nil
	}
	defer release()
	for _, name := range []string{want, want + ".part"} {
		st, err := root.Lstat(name)
		if err != nil || !st.IsDir() {
			continue
		}
		dir, err := root.OpenRoot(name)
		if err != nil {
			continue
		}
		raw, err := read(dir, bundle.ManifestFile, bundle.MaxManifestBytes)
		dir.Close()
		if err != nil {
			continue
		}
		if c, err := decodeCatalog(catalog, raw); err == nil && c.Revision == want {
			return raw
		}
	}
	return nil
}

func (r *remote) catalog(ctx context.Context, store, want string) (*Catalog, error) {
	raw, err := r.get(ctx, CatalogFile, 0, 0, 0, nil)
	if err != nil {
		return nil, err
	}
	manifest, err := r.get(ctx, bundle.ManifestFile, 0, 0, 0, cachedManifest(store, want, raw))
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
			raw, err := r.get(ctx, obj.Path, pos, n, obj.Size, nil)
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

func (r *remote) get(ctx context.Context, name string, off, n, total int64, cached []byte) ([]byte, error) {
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
			if len(cached) != 0 {
				req.Header.Set("If-None-Match", strconv.Quote(digest(cached)))
			}
		}
		body, retry, delay, err := r.request(req, off, n, total, cached)
		cached = nil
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

func (r *remote) request(req *http.Request, off, n, total int64, cached []byte) ([]byte, bool, time.Duration, error) {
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
	if code == http.StatusNotModified {
		if len(cached) > 0 && len(h.Values("ETag")) == 1 && h.Get("ETag") == req.Header.Get("If-None-Match") {
			return cached, false, 0, nil
		}
		return nil, true, 0, errors.New("HTTP 304 without a matching verified body")
	}
	if code != http.StatusOK && code != http.StatusPartialContent {
		retry := code == 408 || code == 429 || code >= 500 && code <= 599
		return nil, retry, retryDelay(h.Get("Retry-After")), fmt.Errorf("HTTP %d", code)
	}
	if coding := h.Get("Content-Encoding"); len(h.Values("Content-Encoding")) > 1 || resp.Uncompressed || coding != "" && !strings.EqualFold(coding, "identity") {
		return nil, false, 0, errors.New("content must use identity encoding")
	}
	limit := int64(bundle.MaxManifestBytes)
	if code == 206 {
		if total == 0 || len(h.Values("Content-Range")) != 1 || h.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, total) {
			return nil, false, 0, errors.New("inconsistent Content-Range")
		}
		limit = n
	} else if len(h.Values("Content-Range")) != 0 {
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
		if len(h.Values("ETag")) > 1 || r.etag != "" && r.etag != tag {
			return nil, false, 0, errChanged
		}
		r.etag = tag
	}
	var buf bytes.Buffer
	read, err := io.Copy(&buf, io.LimitReader(resp.Body, limit+1))
	r.received += read
	if err != nil || total > 0 && int64(buf.Len()) < limit {
		return nil, true, 0, errors.New("interrupted content transfer")
	}
	if int64(buf.Len()) > limit {
		return nil, false, 0, errors.New("content exceeds requested size")
	}
	return buf.Bytes(), false, 0, nil
}
