package ext

import (
	"fmt"
	"reflect"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/dataedit"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/schema"
)

type dataPreview struct {
	owner string
	draw  func(*services.Frame, mathx.Rect, *document.AssetDocument, *dataedit.Doc)
}

// RegisterDataPreview draws above the standard Inspector. The effective value is read-only and valid for this frame.
func RegisterDataPreview[T any](r *Registry, draw func(*services.Frame, mathx.Rect, *document.AssetDocument, uint64, *T)) error {
	td, ok := r.Schema().ByGoType(reflect.TypeFor[T]())
	if !ok || td.Kind != schema.TypeAsset || draw == nil {
		return fmt.Errorf("invalid data preview for %v", reflect.TypeFor[T]())
	}
	if r.HasDataPreview(td) {
		return fmt.Errorf("duplicate data preview for %s", td.FullName)
	}
	if r.dataPreviews == nil {
		r.dataPreviews = make(map[*schema.TypeDescriptor]dataPreview)
	}
	r.dataPreviews[td] = dataPreview{r.ext(), func(f *services.Frame, area mathx.Rect, owner *document.AssetDocument, doc *dataedit.Doc) {
		draw(f, area, owner, doc.Revision(), (*T)(doc.Ptr()))
	}}
	return nil
}

func (r *Registry) HasDataPreview(td *schema.TypeDescriptor) bool {
	v, ok := r.dataPreviews[td]
	_, disabled := r.disabled[v.owner]
	return ok && !disabled
}

func (r *Registry) DrawDataPreview(f *services.Frame, area mathx.Rect, owner *document.AssetDocument, doc *dataedit.Doc) mathx.Rect {
	if doc == nil || doc.ID != owner.Asset || doc.Ptr() == nil || !r.HasDataPreview(doc.Type) {
		return area
	}
	v := r.dataPreviews[doc.Type]
	ui := f.UI
	ui.PushID("record-preview")
	defer ui.PopID()
	ui.Region(area)
	defer ui.PopCursor()
	Safe(v.owner, r, func() { v.draw(f, area, owner, doc) })
	used := max(0, min(area.H, ui.Cursor().Y-area.Y))
	area.Y += used
	area.H -= used
	return area
}
