//go:build aego_export_smoke && windows && amd64

package native

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// A throwaway executable handles its own private exception. No WER registration or system policy changes.
func TestLocalCoreIdentity(t *testing.T) {
	c := Detect()
	if c.Provider != "WER" || c.Format != "minidump" {
		t.Fatal(c)
	}
	t.Logf("WER LocalDumps configured=%t, isolated child uses MiniDumpNormal", c.Configured)
	const src = `
#include <windows.h>
#include <dbghelp.h>
static LONG CALLBACK capture(EXCEPTION_POINTERS *ep) {
    if (ep->ExceptionRecord->ExceptionCode != 0xe0000101) return EXCEPTION_CONTINUE_SEARCH;
    HANDLE file=CreateFileW(L"child.dmp",GENERIC_WRITE,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
    if(file==INVALID_HANDLE_VALUE) ExitProcess(2);
    MINIDUMP_EXCEPTION_INFORMATION e={GetCurrentThreadId(),ep,FALSE};
    BOOL ok=MiniDumpWriteDump(GetCurrentProcess(),GetCurrentProcessId(),file,MiniDumpNormal,&e,NULL,NULL);
    CloseHandle(file);
    ExitProcess(ok ? 0 : 3);
}
void entry(void) {
    if(!AddVectoredExceptionHandler(1, capture)) ExitProcess(4);
    RaiseException(0xe0000101,0,0,NULL);
    ExitProcess(1);
}
`
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"child", "other"} {
		buildChild(t, dir, name, src, "clang-cl.exe", "-fuse-ld=lld", "/nologo", "/Z7", "/Od", "/GS-", "/Fe"+name+".exe", name+".c", "/link", "/entry:entry", "/subsystem:console", "/incremental:no", "/debug:full", "kernel32.lib", "dbghelp.lib")
	}
	cmd := exec.CommandContext(t.Context(), path("child.exe"))
	cmd.Dir = dir
	cmd.Env = []string{"TEMP=" + dir, "TMP=" + dir}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	checkNativeReport(t, cmd.Process.Pid, path("child.dmp"), path("child.exe"), path("child.pdb"), path("other.exe"), path("other.pdb"))
}
