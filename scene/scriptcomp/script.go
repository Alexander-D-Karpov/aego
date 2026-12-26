package scriptcomp

import (
	"slices"
	"unsafe"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene"
)

const ScriptName = "engine.Script"

var ScriptTypeID = schema.HashName(ScriptName)

func ScriptsOf(s *scene.Scene, h scene.NodeHandle) (*ScriptComponent, bool) {
	p, ok := s.GetByType(h, ScriptTypeID)
	if !ok {
		return nil, false
	}
	return (*ScriptComponent)(p), true
}

type Attachment struct {
	TypeName string
	Enabled  bool
	Props    schema.PropertyBag
	Unknown  []aetext.Field
}

func (a *Attachment) Clone() Attachment {
	out := *a
	out.Props = a.Props.Clone()
	out.Unknown = slices.Clone(a.Unknown)
	for i := range out.Unknown {
		out.Unknown[i].Value = a.Unknown[i].Value.Clone()
	}
	return out
}

func (a *Attachment) Is(td *schema.TypeDescriptor) bool {
	if a.TypeName == td.FullName {
		return true
	}
	for _, f := range td.Former {
		if a.TypeName == f {
			return true
		}
	}
	return false
}

type ScriptComponent struct {
	Attachments []Attachment `aego:"-"`
}

func (c *ScriptComponent) Index(name string) int {
	for i := range c.Attachments {
		if c.Attachments[i].TypeName == name {
			return i
		}
	}
	return -1
}

func (c *ScriptComponent) Find(td *schema.TypeDescriptor) *Attachment {
	for i := range c.Attachments {
		if c.Attachments[i].Is(td) {
			return &c.Attachments[i]
		}
	}
	return nil
}

type Overlay struct{}

func (Overlay) Bag(s *scene.Scene, h scene.NodeHandle, td *schema.TypeDescriptor) (unsafe.Pointer, bool) {
	sc, ok := ScriptsOf(s, h)
	if !ok {
		return nil, false
	}
	a := sc.Find(td)
	if a == nil {
		return nil, false
	}
	return unsafe.Pointer(&a.Props), true
}

func Options() []schema.Option {
	return []schema.Option{schema.Name(ScriptName), schema.Doc("Holds the Aego Script attachments of a node."), schema.FullClone(cloneScripts)}
}

func cloneScripts(dst, src *ScriptComponent) {
	if src.Attachments == nil {
		dst.Attachments = nil
		return
	}
	attachments := make([]Attachment, len(src.Attachments))
	for i := range src.Attachments {
		attachments[i] = src.Attachments[i].Clone()
	}
	dst.Attachments = attachments
}

func Register(t *scene.Types) error {
	if err := scene.RegisterComponent[ScriptComponent](t, Options()...); err != nil {
		return err
	}
	t.SetOverlay(Overlay{})
	return nil
}
