package locindex

import "go.akarpov.ru/aego/format/dialogue"

// Dialogue indexes a complete validated revision, including unavailable answers and locked hints.
func (i *Index) Dialogue(path string, data []byte) error {
	doc, err := dialogue.Parse(data, path)
	if err != nil {
		return err
	}
	doc.VisitKeys(func(id, field, key string) { i.Add(Use{Path: path, Element: id, Field: field, Key: key}) })
	return nil
}
