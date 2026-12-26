//go:build ignore

// genweblighting prepares the shared GPU integration fixture. Browser/player code embeds AESH only and never imports shaderx or expands source includes.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/render/shaderx"
)

func main() {
	check := flag.Bool("check", false, "verify the tracked shaders without rewriting them")
	flag.Parse()
	files, err := filepath.Glob("tests/lightinggolden/fixtures/*.aeshader")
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
		u, diags := shaderx.Parse(src, file, func(path string) (string, []byte, error) {
			p := "shaders/include/" + strings.TrimPrefix(path, "engine/")
			data, err := fs.ReadFile(res.FS(), p)
			return "engine/" + p, data, err
		})
		if len(diags) > 0 {
			panic(fmt.Sprintf("%s: %v", file, diags))
		}
		data := asset.EncodeShader(asset.BuildShader(u))
		dst := strings.TrimSuffix(file, ".aeshader") + ".aesh"
		if *check {
			current, err := os.ReadFile(dst)
			if err != nil || !bytes.Equal(current, data) {
				fmt.Fprintf(os.Stderr, "%s is missing or stale. Run go run ./tools/genweblighting/main.go\n", dst)
				os.Exit(1)
			}
			continue
		}
		if err := os.WriteFile(dst, data, 0644); err != nil {
			panic(err)
		}

	}
}
