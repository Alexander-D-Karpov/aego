MODULE_CI += test-gameui

.PHONY: test-gameui test-gameui-fast

ci-fast: test-gameui-fast

test-gameui-fast:
	go test -tags aego_nonative ./format/uidoc ./render/text/shaped ./modules/gameui

test-gameui:
	go test -count=1 ./format/uidoc ./render/text/shaped ./modules/gameui/...
	go test -count=1 -run '^TestGameUI(Screen|Relay|Agent|Platformer|Topdown|Station)' ./tests/integration

.PHONY: test-gameui-web

test-gameui-web:
	@test -n "$(GAMEUI_EXPORT)" && test -n "$(GAMEUI_SHOTS)"
	xvfb-run -a env MOZ_WEBRENDER=1 node tools/websmoke/gameui.mjs "$(GAMEUI_EXPORT)" "$(GAMEUI_SHOTS)"
