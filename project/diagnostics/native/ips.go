package native

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type appleImage struct {
	UUID string `json:"uuid"`
	Arch string `json:"arch"`
	Path string `json:"path"`
}

// Modern .ips crash reports contain two JSON documents. Match only the crashed executable.
func verifyIPS(pid int, src io.Reader, exe, debug *artifact) (Match, error) {
	var meta struct {
		Bug   string `json:"bug_type"`
		Slice string `json:"slice_uuid"`
	}
	var body struct {
		PID        int
		ProcPath   string
		UsedImages []appleImage
	}
	dec := json.NewDecoder(src)
	if dec.Decode(&meta) != nil || meta.Bug != "309" || dec.Decode(&body) != nil || dec.Decode(new(json.RawMessage)) != io.EOF || body.ProcPath == "" || len(body.UsedImages) == 0 {
		return Match{}, errInvalidReport
	}
	if body.PID != pid {
		return Match{}, fmt.Errorf("report PID: %w", errIdentityMismatch)
	}
	var main appleImage
	for _, im := range body.UsedImages {
		if im.Path == body.ProcPath {
			if main.Path != "" {
				return Match{}, errInvalidReport
			}
			main = im
		}
	}
	// DiagnosticReports can redact the process and image paths differently.
	if main.Path == "" && meta.Slice != "" && strings.Contains(body.ProcPath, "*") {
		for _, im := range body.UsedImages {
			if strings.EqualFold(im.UUID, meta.Slice) {
				if main.UUID != "" {
					return Match{}, errInvalidReport
				}
				main = im
			}
		}
	}
	if main.UUID == "" || meta.Slice != "" && !strings.EqualFold(meta.Slice, main.UUID) {
		return Match{}, fmt.Errorf("main image or slice: %w", errIdentityMismatch)
	}
	arch := map[string]uint32{"arm64": 0x0100000c, "x86_64": 0x01000007}[main.Arch]
	if arch == 0 {
		return Match{}, errInvalidReport
	}
	build, err := machUUID(exe, arch, 2)
	if err != nil {
		return Match{}, err
	}
	id, err := machUUID(debug, arch, 10)
	if err != nil {
		return Match{}, err
	}
	if id != build {
		return Match{}, fmt.Errorf("dSYM UUID: %w", errIdentityMismatch)
	}
	if !strings.EqualFold(strings.ReplaceAll(main.UUID, "-", ""), build) {
		return Match{}, fmt.Errorf("image UUID: %w", errIdentityMismatch)
	}
	return Match{Format: "ips", Build: build, Architecture: main.Arch, Process: pid}, nil
}

// Thin, little-endian Mach-O 64. Read only the bounded load command table.
func machUUID(f *artifact, arch, kind uint32) (string, error) {
	head, err := f.read(0, 32)
	if err != nil || u32(head) != 0xfeedfacf || u32(head[4:]) != int64(arch) || u32(head[12:]) != int64(kind) {
		return "", errInvalidReport
	}
	commands, err := f.read(32, u32(head[20:]))
	if err != nil {
		return "", err
	}
	var id string
	var dwarf bool
	for count := u32(head[16:]); count > 0; count-- {
		if len(commands) < 8 {
			return "", errInvalidReport
		}
		size := u32(commands[4:])
		if size < 8 || size > int64(len(commands)) || size%8 != 0 {
			return "", errInvalidReport
		}
		cmd := commands[:size]
		switch u32(cmd) {
		case 0x1b: // LC_UUID
			if size != 24 || id != "" {
				return "", errInvalidReport
			}
			id = hex.EncodeToString(cmd[8:])
		case 0x19: // LC_SEGMENT_64
			if size >= 72 && string(cmd[8:16]) == "__DWARF\x00" {
				offset, length := binary.LittleEndian.Uint64(cmd[40:]), binary.LittleEndian.Uint64(cmd[48:])
				dwarf = length > 0 && length <= uint64(f.size) && offset <= uint64(f.size)-length
			}
		}
		commands = commands[size:]
	}
	if len(commands) != 0 || id == "" || id == "00000000000000000000000000000000" || kind == 10 && !dwarf {
		return "", errInvalidReport
	}
	return id, nil
}
