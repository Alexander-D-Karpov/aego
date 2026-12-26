package fontpack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
)

const MaxFamily = 128 << 10
const familyHeader = "AEFF\x01\x00\x00\x00"

type Range struct{ First, Last rune }
type Member struct {
	Asset  string
	Weight int
	Italic bool
	Ranges []Range `json:",omitempty"`
}

type Profile struct {
	Version       int
	Size, Leading float32
	Weight        int
	Italic        bool
	Faces         []Member
	Samples       string
	Input         string
}

func ParseProfile(raw []byte) (Profile, error) {
	var p Profile
	if len(raw) > MaxFamily || !utf8.Valid(raw) {
		return p, fmt.Errorf("invalid UTF-8 or oversized font profile")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return p, err
	}
	if _, err := d.Token(); err != io.EOF {
		return p, fmt.Errorf("unexpected data after font profile")
	}
	return p, p.Validate()
}

func (p Profile) Validate() error {
	if p.Version != Version {
		return fmt.Errorf("unsupported font profile version %d", p.Version)
	}
	if !(p.Size >= 1 && p.Size <= 512 && p.Leading >= 0 && p.Leading <= 1024) || p.Weight < 1 || p.Weight > 1000 {
		return fmt.Errorf("invalid profile size, leading or weight")
	}
	if len(p.Faces) < 1 || len(p.Faces) > 16 || len(p.Samples) > 8192 || len(p.Input) > 65536 {
		return fmt.Errorf("expected 1–16 faces, up to 8 KiB of preview text and 64 KiB of input characters")
	}
	seen := map[ids.AssetID]bool{}
	for i, m := range p.Faces {
		id, err := ids.ParseAssetID(m.Asset)
		if err != nil || id.IsZero() || seen[id] || m.Weight < 1 || m.Weight > 1000 || len(m.Ranges) > 64 {
			return fmt.Errorf("invalid or repeated face %d", i+1)
		}
		seen[id] = true
		for _, r := range m.Ranges {
			if r.First < 0 || r.Last < r.First || r.Last > utf8.MaxRune || r.First <= 0xdfff && r.Last >= 0xd800 {
				return fmt.Errorf("face %d has an invalid Unicode range", i+1)
			}
		}
	}
	return nil
}

func (p Profile) Ordered() []Member {
	result := slices.Clone(p.Faces)
	dist := func(m Member) int {
		d := max(m.Weight-p.Weight, p.Weight-m.Weight)
		if m.Italic != p.Italic {
			d += 1000
		}
		return d
	}
	slices.SortStableFunc(result, func(a, b Member) int { return dist(a) - dist(b) })
	return result
}

func (p Profile) IDs() []ids.AssetID {
	out := make([]ids.AssetID, len(p.Faces))
	for i, m := range p.Faces {
		out[i], _ = ids.ParseAssetID(m.Asset)
	}
	return out
}
func (p Profile) Binary() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(p)
	if len(raw) > MaxFamily {
		return nil, fmt.Errorf("oversized font profile")
	}
	return append([]byte(familyHeader), raw...), err
}
func IsProfile(raw []byte) bool { return bytes.HasPrefix(raw, []byte("AEFF")) }
func DecodeProfile(raw []byte) (Profile, error) {
	if !bytes.HasPrefix(raw, []byte(familyHeader)) {
		return Profile{}, fmt.Errorf("invalid font profile version")
	}
	return ParseProfile(raw[len(familyHeader):])
}
func Validate(raw []byte) error {
	if IsProfile(raw) {
		_, err := DecodeProfile(raw)
		return err
	}
	_, _, err := Decode(raw)
	return err
}
