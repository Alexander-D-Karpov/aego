// Package fontpack bounds and identifies prepared single-face OpenType assets.
package fontpack

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

const Version = 1
const MaxBytes = 24 << 20
const MaxNotice = 64 << 10
const header = 16

// CheckDirectory restricts the runtime to uncompressed SFNT files.
func CheckDirectory(src []byte) error {
	if len(src) < 12 || len(src) > MaxBytes || string(src[:4]) != "OTTO" && binary.BigEndian.Uint32(src) != 0x10000 {
		return fmt.Errorf("expected a single TTF or OTF up to %d bytes", MaxBytes)
	}
	count := int(binary.BigEndian.Uint16(src[4:]))
	start := 12 + 16*count
	if count < 1 || count > 128 || start > len(src) {
		return fmt.Errorf("invalid font directory")
	}
	tags := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		r := src[12+16*i:]
		k := string(r[:4])
		off, n := uint64(binary.BigEndian.Uint32(r[8:])), uint64(binary.BigEndian.Uint32(r[12:]))
		if tags[k] || off < uint64(start) || off+n > uint64(len(src)) {
			return fmt.Errorf("invalid table %q", k)
		}
		tags[k] = true
	}
	if !tags["head"] || !tags["maxp"] || !tags["cmap"] || (!tags["glyf"] && !tags["CFF "] && !tags["CFF2"]) {
		return fmt.Errorf("font has no usable outline or character mapping")
	}
	return nil
}

func Encode(src, notice []byte) ([]byte, error) {
	if err := CheckDirectory(src); err != nil {
		return nil, err
	}
	if len(notice) > MaxNotice || !utf8.Valid(notice) {
		return nil, fmt.Errorf("invalid font notice")
	}
	out := make([]byte, header+len(src)+len(notice))
	copy(out, "AEFN")
	binary.LittleEndian.PutUint32(out[4:], Version)
	binary.LittleEndian.PutUint32(out[8:], uint32(len(src)))
	binary.LittleEndian.PutUint32(out[12:], uint32(len(notice)))
	copy(out[header:], src)
	copy(out[header+len(src):], notice)
	return out, nil
}

func Decode(raw []byte) (src, notice []byte, err error) {
	if len(raw) < header || string(raw[:4]) != "AEFN" || binary.LittleEndian.Uint32(raw[4:]) != Version {
		return nil, nil, fmt.Errorf("invalid or unsupported AEFN header")
	}
	n, m := binary.LittleEndian.Uint32(raw[8:]), binary.LittleEndian.Uint32(raw[12:])
	if n > MaxBytes || m > MaxNotice || int(n+m)+header != len(raw) || !utf8.Valid(raw[header+n:]) {
		return nil, nil, fmt.Errorf("invalid font section sizes or notice")
	}
	src = raw[header : header+n]
	if err := CheckDirectory(src); err != nil {
		return nil, nil, err
	}
	return src, raw[header+n:], nil
}
