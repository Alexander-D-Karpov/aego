# Portable typesetting dependencies

Vendored as source for game modules that replace Aego with a local engine path. No Go module edits are needed in user projects.

* [go-text/typesetting v0.3.5](https://github.com/go-text/typesetting/tree/v0.3.5) supplies OpenType parsing, script runs, bidirectional ordering, segmentation and the Go port of HarfBuzz. The distribution includes the upstream BSD-3-Clause option in typesetting/LICENSE and the HarfBuzz notices in typesetting/harfbuzz/LICENSE.
* [x/image v0.23.0](https://github.com/golang/image/tree/v0.23.0) supplies fixed-point coordinates, the portable vector rasterizer and the TIFF and CCITT dependencies of the font reader. See ximage/LICENSE and ximage/PATENTS.
* [Unicode data notice](https://www.unicode.org/license.txt) is reproduced in Unicode.txt. Keep the applicable notice with the tables.

Run `python3 tools/typography/vendor.py` to verify the tree. For an update, review upstream changes and notices, update the pinned versions, checksums and package list in that script, then run it with `--write` and review the diff. Run the font fixtures on native and js/wasm and compare against the same faces in HarfBuzz. Check WASM budgets and exported notices.

The script rewrites import paths, uses the portable rasterizer on all architectures and formats Go sources. It omits tests, generators, assembly, font discovery, fixtures and unused packages.
