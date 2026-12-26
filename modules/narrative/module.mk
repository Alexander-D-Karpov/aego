MODULE_CI += test-story-wasm

.PHONY: test-story-fast test-story-wasm

ci-fast: test-story-fast

test-story-fast:
	go test -tags aego_nonative ./format/dialogue/... ./format/sequence ./format/captions ./format/capture ./format/matroska
	go test -tags aego_nonative -run '^Test(ScheduledRenderAllocs|Tap.*|ReadyPCM.*|Live.*|SequenceLastTick|SequenceExternalRequest)$$' ./modules/audio/core/mix ./render/recording ./modules/narrative

test-story-wasm:
	GOOS=js GOARCH=wasm go test -tags aego_nonative -exec="env GOMAXPROCS=1 $(WASM_EXEC)" -count=1 -run '^Test(PreparedGraph|BoundedLoops|AirlockSkipMatrix|SubtitleChanges|FractionalCut|VariablePresentation|RejectMalformed|SequenceLastTick)$$' ./format/dialogue ./format/sequence ./format/captions ./format/capture ./format/matroska ./modules/narrative
