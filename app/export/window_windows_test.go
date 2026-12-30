//go:build aego_export_smoke && windows

package export

import (
	"context"
	"errors"
	"syscall"
	"time"
	"unsafe"
)

func hideGameWindow(ctx context.Context, pid int) error {
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	user := syscall.NewLazyDLL("user32.dll")
	enumerate := user.NewProc("EnumWindows")
	owner := user.NewProc("GetWindowThreadProcessId")
	visible := user.NewProc("IsWindowVisible")
	show := user.NewProc("ShowWindowAsync")
	var window uintptr
	matches := func(hwnd uintptr) bool {
		var id uint32
		owner.Call(hwnd, uintptr(unsafe.Pointer(&id)))
		return int(id) == pid
	}
	callback := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if matches(hwnd) {
			if v, _, _ := visible.Call(hwnd); v != 0 {
				window = hwnd
				return 0
			}
		}
		return 1
	})
	for window == 0 && ctx.Err() == nil {
		enumerate.Call(callback, 0)
		time.Sleep(40 * time.Millisecond)
	}
	if window == 0 {
		return errors.New("game window did not appear")
	}
	for _, mode := range []uintptr{0, 5} { // SW_HIDE, SW_SHOW
		if !matches(window) {
			return errors.New("game window changed owner")
		}
		show.Call(window, mode)
		for {
			v, _, _ := visible.Call(window)
			if (v == 0) == (mode == 0) {
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(220 * time.Millisecond)
	}
	return nil
}
