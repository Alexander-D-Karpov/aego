// Package native inspects explicitly supplied local artifacts without collecting or copying memory.
package native

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Capability struct {
	System     string `json:"system"`
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
	Format     string `json:"format"`
	Verifier   bool   `json:"verifier"`
}

func Detect() Capability {
	c := Capability{System: runtime.GOOS, Provider: "unknown"}
	switch runtime.GOOS {
	case "linux":
		c.Format = "elf64"
		c.Verifier = runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
		data, err := os.ReadFile("/proc/sys/kernel/core_pattern")
		if err == nil {
			c.Provider, c.Configured = linuxPolicy(strings.TrimSpace(string(data)), os.Stat)
		}
	case "darwin":
		c.Format = "ips"
		c.Verifier = runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
		c.Provider = "DiagnosticReports"
		if home, err := os.UserHomeDir(); err == nil {
			info, err := os.Stat(filepath.Join(home, "Library", "Logs", c.Provider))
			c.Configured = err == nil && info.IsDir()
		}
	case "windows":
		c.Format = "minidump"
		c.Verifier = runtime.GOARCH == "amd64"
		c.Provider = "WER"
		c.Configured = werAvailable()
	case "js":
		c.Provider = "browser"
		c.Format = "js-wasm-summary"
	}
	return c
}

func linuxPolicy(pattern string, stat func(string) (os.FileInfo, error)) (string, bool) {
	if pattern == "" {
		return "none", false
	}
	if pattern[0] != '|' {
		return "core-file", true
	}
	fields := strings.Fields(pattern[1:])
	if len(fields) == 0 || !filepath.IsAbs(fields[0]) {
		return "unknown", false
	}
	provider := "core-pipe"
	if filepath.Base(fields[0]) == "systemd-coredump" {
		provider = "systemd-coredump"
	}
	file, err := stat(fields[0])
	return provider, err == nil && file.Mode().IsRegular() && file.Mode().Perm()&0111 != 0
}
