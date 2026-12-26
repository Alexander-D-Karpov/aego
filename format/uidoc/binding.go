package uidoc

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/format/aetext"
)

// Binding is a declarative projection of one named input onto one property.
type Binding struct {
	Source, Path, Target, Mode, Transform, Format, Round string
	Fallback                                             aetext.Value
	Optional                                             bool
}

func (b Binding) Editable() bool { return b.Mode == "commit" }

func (e *Element) parseBindings(v aetext.Value) error {
	if v.Kind != aetext.VList || len(v.List) > 8 {
		return fmt.Errorf("expected up to eight bindings")
	}
	for _, q := range v.List {
		if q.Kind != aetext.VStruct {
			return fmt.Errorf("binding must be a record")
		}
		b := Binding{Mode: "read"}
		fields := map[string]*string{"source": &b.Source, "path": &b.Path, "target": &b.Target, "mode": &b.Mode, "transform": &b.Transform, "format": &b.Format, "round": &b.Round}
		for _, f := range q.Obj {
			x := f.Value
			switch f.Name {
			case "fallback":
				if !slices.Contains([]aetext.ValueKind{aetext.VInt, aetext.VFloat, aetext.VString, aetext.VBool}, x.Kind) {
					return fmt.Errorf("invalid fallback")
				}
				b.Fallback = x
			case "optional":
				if x.Kind != aetext.VBool {
					return fmt.Errorf("expected optional flag")
				}
				b.Optional = x.Bool
			default:
				dst := fields[f.Name]
				if dst == nil {
					return fmt.Errorf("unknown binding field %q", f.Name)
				}
				switch x.Kind {
				case aetext.VIdent:
					*dst = x.Ident
				case aetext.VString:
					*dst = x.Str
				default:
					return fmt.Errorf("expected string for binding %s", f.Name)
				}
			}
		}
		if err := b.validate(e.Kind); err != nil {
			return fmt.Errorf("binding %s → %s: %w", b.Path, b.Target, err)
		}
		for _, old := range e.Bindings {
			if b.Target == old.Target {
				return fmt.Errorf("more than one binding for %s", b.Target)
			}
			if b.Editable() && old.Editable() {
				return fmt.Errorf("only one commit destination is allowed")
			}
		}
		e.Bindings = append(e.Bindings, b)
	}
	return nil
}

func (b Binding) validate(kind string) error {
	if b.Path == "" || len(b.Path) > 256 || strings.ContainsAny(b.Path, "\n\r\x00") || len(b.Format) > 1024 {
		return fmt.Errorf("invalid path or format")
	}
	if !slices.Contains([]string{"once", "read", "commit"}, b.Mode) {
		return fmt.Errorf("unknown update mode %q", b.Mode)
	}
	switch b.Source {
	case "component", "script":
		i := strings.LastIndexByte(b.Path, '.')
		if i <= 0 || i == len(b.Path)-1 {
			return fmt.Errorf("use Type.field")
		}
	case "param", "setting":
	case "action", "locale":
		if b.Editable() {
			return fmt.Errorf("%s is read-only", b.Source)
		}
	default:
		return fmt.Errorf("unsupported source %q", b.Source)
	}
	writable := false
	switch b.Target {
	case "payload":
		if kind != "button" {
			return fmt.Errorf("expected a button")
		}
	case "text":
		writable = kind == "textInput"
	case "checked":
		if kind != "checkbox" && kind != "toggle" {
			return fmt.Errorf("expected checkbox or toggle")
		}
		writable = true
	case "value", "min", "max":
		if kind != "progress" && kind != "slider" && kind != "stepper" {
			return fmt.Errorf("expected numeric control")
		}
		writable = b.Target == "value" && kind != "progress"
	case "selection":
		if kind != "dropdown" && kind != "list" && kind != "tabs" {
			return fmt.Errorf("expected a list control")
		}
		writable = true
	case "visible", "enabled":
	default:
		return fmt.Errorf("unknown target")
	}
	if b.Editable() && !writable {
		return fmt.Errorf("unsupported commit destination")
	}
	if b.Round != "" && (!slices.Contains([]string{"nearest", "floor", "ceil", "truncate"}, b.Round) || b.Target != "value") {
		return fmt.Errorf("invalid rounding policy")
	}
	if b.Format != "" && (b.Target != "text" || !strings.Contains(b.Format, "{value}") || b.Editable()) {
		return fmt.Errorf("use {value} in a read-only text format")
	}
	switch b.Transform {
	case "":
	case "invert":
		if b.Target != "checked" && b.Target != "enabled" && b.Target != "visible" {
			return fmt.Errorf("invert needs a boolean")
		}
	case "normalize":
		if b.Target != "value" || b.Editable() {
			return fmt.Errorf("normalize needs a read-only range")
		}
	case "positive":
		if b.Editable() || b.Target != "checked" && b.Target != "enabled" && b.Target != "visible" {
			return fmt.Errorf("positive needs a read-only boolean")
		}
	default:
		return fmt.Errorf("unsupported transform %q", b.Transform)
	}
	if x := b.Fallback.Kind; x != aetext.VInvalid {
		switch b.Target {
		case "value", "min", "max":
			if x != aetext.VFloat && x != aetext.VInt {
				return fmt.Errorf("expected number fallback")
			}
		case "text", "selection", "payload":
			if x != aetext.VString {
				return fmt.Errorf("expected string fallback")
			}
		default:
			if x != aetext.VBool {
				return fmt.Errorf("expected boolean fallback")
			}
		}
	}
	return nil
}
