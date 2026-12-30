package native

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, name string, b []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMacReport(t *testing.T) {
	file := func(kind uint32) []byte {
		buf := make([]byte, 144)
		le := binary.LittleEndian
		le.PutUint32(buf, 0xfeedfacf)
		le.PutUint32(buf[4:], 0x01000007)
		le.PutUint32(buf[12:], kind)
		le.PutUint32(buf[16:], 2)
		le.PutUint32(buf[20:], 96)
		le.PutUint32(buf[32:], 0x1b)
		le.PutUint32(buf[36:], 24)
		copy(buf[40:], []byte("0123456789abcdef"))
		le.PutUint32(buf[56:], 0x19)
		le.PutUint32(buf[60:], 72)
		copy(buf[64:], "__DWARF")
		le.PutUint64(buf[96:], 128)
		le.PutUint64(buf[104:], 16)
		return buf
	}
	exe := fixture(t, "game", file(2))
	debug := fixture(t, "game.dwarf", file(10))
	report := []byte(`{"bug_type":"309"}
 {"pid":1234,"procPath":"/game","usedImages":[{"path":"/lib"},{"arch":"x86_64","uuid":"30313233-3435-3637-3839-616263646566","path":"/game"}]}`)
	path := fixture(t, "game.ips", report)
	got, err := Verify(1234, path, exe, debug)
	if err != nil || got.Format != "ips" || got.Architecture != "x86_64" || got.Process != 1234 {
		t.Fatal(got, err)
	}
	redacted := bytes.Replace(report, []byte(`"procPath":"/game"`), []byte(`"procPath":"/private/*/game"`), 1)
	scoped := bytes.Replace(redacted, []byte(`"309"`), []byte(`"309","slice_uuid":"30313233-3435-3637-3839-616263646566"`), 1)
	if match, err := Verify(1234, fixture(t, "redacted.ips", scoped), exe, debug); err != nil || match != got {
		t.Fatal(match, err)
	}
	for _, bad := range [][]byte{
		redacted, bytes.Replace(scoped, []byte("3031"), []byte("ffff"), 1),
		bytes.Replace(scoped, []byte(`"path":"/lib"`), []byte(`"uuid":"30313233-3435-3637-3839-616263646566"`), 1),
		bytes.Replace(scoped, []byte("/private/*/game"), []byte("/other/game"), 1),
		bytes.Replace(report, []byte("309"), []byte("310"), 1),
		bytes.Replace(report, []byte("3031"), []byte("aaaa"), 1),
		bytes.Replace(report, []byte("/lib"), []byte("/game"), 1),
		bytes.Replace(report, []byte("x86_64"), []byte("arm64"), 1),
		append(bytes.Clone(report), '1'), report[:len(report)-3],
	} {
		if _, err := Verify(1234, fixture(t, "bad.ips", bad), exe, debug); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, at := range []int{4, 20, 36, 40, 64, 104} {
		bad := file(10)
		bad[at] ^= 128
		if _, err := Verify(1234, path, exe, fixture(t, "bad", bad)); err == nil {
			t.Errorf("accepted dSYM mutation at %d", at)
		}
	}
}

func TestMinidump(t *testing.T) {
	le := binary.LittleEndian
	dump, exe, pdb := make([]byte, 256), make([]byte, 1024), make([]byte, 4096)
	put := func(buf []byte, fields map[int]uint32) {
		for at, val := range fields {
			le.PutUint32(buf[at:], val)
		}
	}
	rsds := []byte("RSDS0123456789abcdef\x01\x00\x00\x00file.pdb\x00")
	copy(dump, "MDMP")
	put(dump, map[int]uint32{4: 0xa793, 8: 2, 12: 32, 32: 15, 36: 12, 40: 56, 44: 4, 48: 112, 52: 68, 56: 12, 60: 1, 64: 1234, 68: 1, 80: 8192, 88: 17, 148: uint32(len(rsds)), 152: 180})
	copy(dump[180:], rsds)
	copy(exe, "MZ")
	put(exe, map[int]uint32{60: 64, 64: 0x4550, 68: 0x18664, 72: 17, 84: 240, 88: 0x20b, 144: 8192, 196: 16, 248: 4096, 252: 28, 340: 4096, 344: 512, 348: 512, 524: 2, 528: uint32(len(rsds)), 536: 540})
	copy(exe[540:], rsds)
	copy(pdb, "Microsoft C/C++ MSF 7.00\r\n\x1aDS\x00\x00\x00")
	put(pdb, map[int]uint32{32: 512, 40: 8, 44: 24, 52: 3, 1536: 4, 2048: 4, 2056: 28, 2068: 5, 2560: 20000404, 2568: 1})
	copy(pdb[2572:], rsds[4:20])
	files := [3][]byte{dump, exe, pdb}
	paths := [3]string{fixture(t, "game.dmp", dump), fixture(t, "game.exe", exe), fixture(t, "game.pdb", pdb)}
	got, err := Verify(1234, paths[0], paths[1], paths[2])
	if err != nil || got.Format != "minidump" || got.Process != 1234 || got.Build != "30313233343536373839616263646566-1" {
		t.Fatal(got, err)
	}
	for i, offsets := range [][]int{
		{4, 11, 15, 40, 48, 64, 68, 80, 88, 151, 152, 184, 200},
		{60, 68, 72, 144, 248, 252, 347, 524, 536, 544, 560},
		{32, 40, 47, 52, 1536, 2048, 2059, 2068, 2560, 2568, 2572},
	} {
		for _, at := range offsets {
			buf := bytes.Clone(files[i])
			buf[at] ^= 128
			candidate := paths
			candidate[i] = fixture(t, "bad", buf)
			if _, err := Verify(1234, candidate[0], candidate[1], candidate[2]); err == nil {
				t.Errorf("accepted file %d mutation at %d", i, at)
			}
		}
	}
	le.PutUint32(dump[60:], 0)
	if _, err := Verify(1234, fixture(t, "no-process", dump), paths[1], paths[2]); err == nil {
		t.Fatal("missing process flag accepted")
	}
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(got); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte("file.pdb")) {
		t.Fatal("private path in output")
	}
}

func FuzzNativeReport(f *testing.F) {
	f.Add([]byte("MDMP"))
	f.Add([]byte(`{"bug_type":"309"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 65536 {
			t.Skip()
		}
		a, err := os.CreateTemp(t.TempDir(), "report")
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		if _, err := a.Write(b); err != nil {
			t.Fatal(err)
		}
		src := &artifact{a, int64(len(b))}
		_, _ = verifyIPS(1, io.NewSectionReader(src, 0, src.size), src, src)
		_, _ = machUUID(src, 0x01000007, 10)
		_, _ = verifyMinidump(1, src, src, src)
		_, _ = peCodeView(src, 8192, 0)
		_, _ = pdbCodeView(src)
	})
}
