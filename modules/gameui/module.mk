MODULE_CI += test-gameui

.PHONY: test-gameui test-gameui-fast

ci-fast: test-gameui-fast

test-gameui-fast:
	go test -tags aego_nonative ./format/uidoc ./modules/gameui

test-gameui:
	go test -count=1 ./format/uidoc ./modules/gameui/...
	go test -count=1 -run '^TestGameUIScreen' ./tests/integration
