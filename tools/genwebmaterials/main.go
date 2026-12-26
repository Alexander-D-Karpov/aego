//go:build ignore

// Prepare test shader sources with the native importer model. The wasm test itself embeds AESH only and never imports shaderx or launches a validator.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go.akarpov.ru/aego/engine/res"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/render/shaderx"
)

func main() {
	check := flag.Bool("check", false, "verify the tracked shaders without rewriting them")
	flag.Parse()
	files, err := filepath.Glob("tests/webmaterials/fixtures/*.aeshader")
	if err != nil {
		panic(err)
	}
	if len(files) == 0 {
		panic("missing shader fixtures")
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			panic(err)
		}
		u, diags := shaderx.Parse(src, filepath.Base(file), func(name string) (string, []byte, error) {
			path := "shaders/include/" + strings.TrimPrefix(name, "engine/")
			data, err := fs.ReadFile(res.FS(), path)
			return "engine/" + path, data, err
		})
		if len(diags) > 0 {
			panic(diags)
		}
		data := asset.EncodeShader(asset.BuildShader(u))
		dst := strings.TrimSuffix(file, ".aeshader") + ".aesh"
		if *check {
			current, err := os.ReadFile(dst)
			if err != nil || !bytes.Equal(current, data) {
				fmt.Fprintf(os.Stderr, "%s is missing or stale. Run go run ./tools/genwebmaterials/main.go\n", dst)
				os.Exit(1)
			}
			continue
		}
		if err := os.WriteFile(dst, data, 0644); err != nil {
			panic(err)
		}
		fmt.Println(dst)
	}
}
