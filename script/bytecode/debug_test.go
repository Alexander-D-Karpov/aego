package bytecode

import (
	"bytes"
	"crypto/sha256"
	"reflect"
	"testing"
)

func TestDebugImage(t *testing.T) {
	m := sample()
	const private = "an editor-only comment"
	for i := range m.Functions {
		f := &m.Functions[i]
		f.File = "scripts/player.aes"
		f.Symbols = &Symbols{
			Source: &DebugSource{Text: private, Hash: sha256.Sum256([]byte(private))},
			Points: []Point{{PC: 0, EndPC: 1, Line: 10, Column: 2, EndLine: 10, EndColumn: 4, Start: 32, End: 34}},
			Locals: []Local{{Name: "foo", Type: "int", End: 1}},
		}
	}
	b, err := EncodeDebug(m)
	if err != nil || bytes.Contains(b, []byte(private)) {
		t.Fatal("exported script text", err)
	}
	again, err := EncodeDebug(m)
	if err != nil || !bytes.Equal(again, b) {
		t.Fatal("unstable output")
	}
	back, err := DecodeDebug(b)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range m.Functions {
		f.Symbols.Source.Text = ""
		if !reflect.DeepEqual(f.Symbols, back.Functions[i].Symbols) {
			t.Fatal(i)
		}
	}
	if _, err = Decode(b); err == nil {
		t.Fatal("normal decoder accepted debug image")
	}
	if _, err = DecodeDebug(Encode(m)); err == nil {
		t.Fatal("debug decoder accepted missing map")
	}
	for i := range b {
		b[i] ^= 1
		if _, err = DecodeDebug(b); err == nil {
			t.Fatal("invalid image", i)
		}
		b[i] ^= 1
	}
	m.Functions[0].Symbols.Points[0].EndPC = 1 << 20
	b, err = EncodeDebug(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeDebug(b); err == nil {
		t.Fatal("out-of-range PC")
	}
	m.Functions[0].File = "/tmp/player.aes"
	if _, err = EncodeDebug(m); err == nil {
		t.Fatal("absolute path")
	}
}
