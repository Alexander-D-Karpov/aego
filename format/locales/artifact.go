package locales

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const magic = "AELO\x01"

func (p *Prepared) Binary() ([]byte, error) {
	b, err := json.Marshal(p.Table)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxSource {
		return nil, fmt.Errorf("locale data exceeds limit")
	}
	return append([]byte(magic), b...), nil
}
func Decode(data []byte) (*Prepared, error) {
	raw, ok := bytes.CutPrefix(data, []byte(magic))
	if !ok {
		return nil, fmt.Errorf("expected AELO v1")
	}
	return Parse(raw)
}

// Reject duplicate object fields before decoding, including duplicate keys in translation maps.
func checkKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	var visit func(int) error
	visit = func(depth int) error {
		if depth > 16 {
			return fmt.Errorf("translation data nested too deeply")
		}
		token, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				name, err := d.Token()
				if err != nil {
					return err
				}
				s, ok := name.(string)
				if !ok || seen[s] {
					return fmt.Errorf("byte %d: duplicate or invalid key %q", d.InputOffset(), s)
				}
				seen[s] = true
			}
			if err := visit(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	return visit(0)
}

func ParseArgs(raw string) (Args, error) {
	if len(raw) > maxText {
		return nil, fmt.Errorf("argument data too large")
	}
	data := []byte(raw)
	if err := checkKeys(data); err != nil {
		return nil, err
	}
	var args Args
	if err := json.Unmarshal(data, &args); err != nil {
		return nil, err
	}
	if len(args) > 32 {
		return nil, fmt.Errorf("too many arguments")
	}
	return args, nil
}
