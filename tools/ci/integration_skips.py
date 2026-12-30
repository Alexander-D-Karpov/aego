"""Trace each historical integration skip to its actual result and local functional check."""

import shlex

# The second test exercises behavior under -race. It does not measure cost or call a live provider.
PERFORMANCE = {
    'TestRewindScrubMeasure': 'TestEditorRewindReplaysTheRecording',
    'TestReplayAllocsPerFrame': 'TestPlatformerReplayIsDeterministic',
    'TestAnimatorPanelFrameAllocs': 'TestAnimatorEditsUndoToTheOriginalBytes',
    'TestAnimationPanelFrameAllocs': 'TestAnimationKeyMenuOpensWithTheMouse',
    'TestPaletteFrameAllocs': 'TestMenuBarCreateOpensPalette',
    'TestEditorFrameAllocsDetectsAddedAllocations': 'TestEditorSettledWaitsForScriptRefresh',
    'TestAgentPanelBudgetOn500Messages': 'TestAgentPanelApplyAllForTheTurn',
    'TestAgentPanelIdleAllocs': 'TestAgentEditorIdleWaitsForAvailability',
}
REFERENCES = ('TestReferrersAndReplace', 'TestDeleteBuriesAndResolverSuggests')
WINE = 'TestExportWindowsUnderWine'
PROVIDERS = {
    'TestCodexCodeModeUsesRealEditorBridge': ('TestAgentBridgeEditsTheOpenScene', 'AEGO_CODEX_PROTOCOL_CLI', 'Codex CLI with loopback model'),
    'TestClaudeCallsAnEditorTool': ('TestAgentBridgeEditsTheOpenScene', 'AEGO_AGENT_SMOKE', 'Claude CLI and authorized model'),
    'TestClaudePanelPlatformAndGravity': ('TestAgentPanelAppliesACardAndLogsTheSession', 'AEGO_AGENT_SMOKE', 'Claude CLI and authorized model'),
    'TestLiveAgentVision': ('TestAgentViewPixelsThenEdit', 'AEGO_LIVE_VISION_PROVIDER', 'Codex or Claude with image input'),
    'TestRecordAgentContext': ('TestAgentContextEstimateMatchesUsage', 'AEGO_RECORD_AGENT', 'isolated Claude CLI recorder'),
    'TestCodexCallsAnEditorTool': ('TestCodexPanelToolsUseApprovalHistoryAndDirtyDocument', 'AEGO_CODEX_SMOKE', 'Codex CLI and authorized model'),
}
CHECKS = {**PERFORMANCE, **{n: n for n in REFERENCES}, WINE: 'TestExportPresetBudgetPreservesPrevious',
          **{name: value[0] for name, value in PROVIDERS.items()}}


def reproduction(name):
    command = 'go test -count=1 -timeout=30m -v -run ' + shlex.quote('^' + name + '$') + ' ./tests/integration'
    if name in PERFORMANCE:
        return 'uninstrumented performance run', 'make test-integration-perf'
    if name in REFERENCES:
        return 'generated scene with two sprites', command.replace('go test ', 'go test -race ')
    if name == WINE:
        return ('Linux, MinGW amd64, Windows SDL and Wine with Xvfb',
                'export CC_WINDOWS_AMD64=x86_64-w64-mingw32-gcc && '
                'CC="$CC_WINDOWS_AMD64" GOOS=windows GOARCH=amd64 make bootstrap && '
                'WINEPREFIX="$(mktemp -d)/wine" xvfb-run -a ' + command)
    _, key, requires = PROVIDERS[name]
    value = {'AEGO_CODEX_PROTOCOL_CLI': '"$(command -v codex)"', 'AEGO_LIVE_VISION_PROVIDER': 'codex'}.get(key, '1')
    return requires, key + '=' + value + ' ' + command


def audit(groups):
    results = {name: status for group in groups for name, status in group.get('topLevel', {}).items()}
    skipped = {s['name']: s for group in groups for s in group.get('skipped', [])}
    rows, problems = [], []
    for name, check in sorted(CHECKS.items()):
        original, functional = results.get(name, 'NOT_RUN'), results.get(check, 'NOT_RUN')
        detail = skipped.get(name, {})
        if original != 'PASS' and not (original == 'SKIP' and detail.get('requires')):
            problems.append(f'{name}: missing result or unexplained skip')
        if functional != 'PASS' or any(n.startswith(check + '/') for n in skipped):
            problems.append(f'{name}: missing functional coverage by {check}')
        needs, command = reproduction(name)
        rows.append(dict(test=name, race=original, reason=detail.get('reasonOutput', '').strip(),
                         requirements=needs, rerun=command, functionalTest=check, functionalRace=functional))
    return rows, problems
