//go:build js && !aego_editor

package playground

import "go.akarpov.ru/aego/app/assembly"

// The standalone code playground does not load user interface documents.
func Catalog() assembly.Catalog { return baseCatalog() }
