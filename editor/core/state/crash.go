package state

import "go.akarpov.ru/aego/project/diagnostics"

type CrashReport = diagnostics.CrashReport
type CrashFrame = diagnostics.CrashFrame

func CrashReports(root string) []CrashReport { return diagnostics.CrashReports(root) }
