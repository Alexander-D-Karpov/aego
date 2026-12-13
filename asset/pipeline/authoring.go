package pipeline

// Trusted structured importers can participate in the working generation transaction through this optional interface.
type workingSourceImporter interface {
	WorkingSourcePreview() bool
}

func workingSourceCompatible(imp Importer) bool {
	if imp == nil {
		return false
	}
	if imp.ID() == "texture" {
		return true
	}
	capability, ok := imp.(workingSourceImporter)
	return ok && capability.WorkingSourcePreview()
}
