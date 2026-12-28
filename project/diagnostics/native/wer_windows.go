package native

import "syscall"

// Only inspect the preexisting machine policy. Never enable LocalDumps for the user.
func werAvailable() bool {
	key, err := syscall.UTF16PtrFromString(`SOFTWARE\Microsoft\Windows\Windows Error Reporting\LocalDumps`)
	if err != nil {
		return false
	}
	var h syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, key, 0, syscall.KEY_READ, &h) != nil {
		return false
	}
	syscall.RegCloseKey(h)
	return true
}
