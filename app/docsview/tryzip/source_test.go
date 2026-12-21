package tryzip

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io/fs"
	"testing"
)

func fixture(t *testing.T, method uint16, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range names {
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMultipleReplacements(t *testing.T) {
	names := []string{"intro", "assets/линия", "retained", "scene"}
	raw := fixture(t, zip.Store, names...)
	backup := bytes.Clone(raw)
	a, err := Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := a.Replace(map[string][]byte{"missing": nil}); err == nil || b != nil {
		t.Fatal("unknown entry")
	}
	if b, err := a.Replace(nil); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("no-op changed source")
	}
	edited := map[string][]byte{"intro": nil, "assets/линия": bytes.Repeat([]byte("signal"), 1024), "scene": []byte("x")}
	out, err := a.Replace(edited)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	z, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	actual := z.Files()
	if len(r.File) != len(names) || len(actual) != len(names) {
		t.Fatal("lost entries")
	}
	for i, name := range names {
		want, ok := edited[name]
		if !ok {
			want = []byte(name)
		}
		got, err := fs.ReadFile(r, name)
		if err != nil || r.File[i].Name != name || !bytes.Equal(want, got) || !bytes.Equal(want, actual[name]) {
			t.Fatalf("wrong content or CRC for %q: %v", name, err)
		}
	}
	if !bytes.Equal(raw, backup) {
		t.Fatal("mutated source")
	}
}

func TestInvalidArchive(t *testing.T) {
	reject := func(raw []byte) {
		t.Helper()
		if a, err := Open(raw); err == nil || a != nil {
			t.Fatal("accepted malformed archive")
		}
	}
	for _, name := range []string{".", "../a", "a/../b", "a\\b", "a", "C:/tmp"} {
		reject(fixture(t, zip.Store, "a", name))
	}
	reject(fixture(t, zip.Deflate, "file"))
	raw := fixture(t, zip.Store, "first", "second")
	for i := range raw {
		reject(raw[:i])
	}
	root := int(binary.LittleEndian.Uint32(raw[len(raw)-6:]))
	for _, i := range []int{0, 6, 14, 18, 22, 26, 28, 30, 35, 40, root, root + 16, root + 28, root + 42, len(raw) - 6} {
		damaged := bytes.Clone(raw)
		binary.LittleEndian.PutUint32(damaged[i:], ^uint32(0))
		reject(damaged)
	}
}
