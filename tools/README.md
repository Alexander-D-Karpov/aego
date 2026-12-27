# Development tools

This directory contains generators and maintenance utilities for Aego's assets, documentation, platform dependencies, and releases. Checks such as dependency analysis and browser smoke tests help keep the engine and its outputs consistent.

Start with `make ci-fast` for the offline fixtures. Use `make component-try` for the native and browser experiments. Set `AEGO_TRY_WORKERS=3` for isolated concurrent browser sessions. A single worker is the local default.

For the component checks on Linux CI, Chromium uses ANGLE with Mesa under
Xvfb. To reproduce this locally, set `AEGO_TRY_CHROMIUM_ANGLE=gl` and
`AEGO_TRY_FIREFOX_HEADED=1` inside a private Xvfb session. The web benchmarks
keep their own SwiftShader baseline.

| Manual check | Entry point |
| --- | --- |
| Documentation at narrow widths | `websmoke/docs-layout.mjs` |
| Escape, focus and pause in the platformer | `websmoke/menu-escape.mjs` |
| Streaming in a development export | `websmoke/topdown-streaming.mjs` |
| Compare two local builds | `node tools/websmoke/profile-pair.mjs BEFORE_SITE AFTER_SITE OUTPUT_DIRECTORY` |
| Replay a project authored from an empty directory | `check-agent-game.sh` |

The [Art Studio release guide](artstudio/release/README.md) covers the standalone build, server configuration and browser checks.
