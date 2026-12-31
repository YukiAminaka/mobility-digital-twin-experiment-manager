package unity

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	enumWindows = user32.NewProc("EnumWindows")
	windowPID   = user32.NewProc("GetWindowThreadProcessId")
	visible     = user32.NewProc("IsWindowVisible")
	postMessage = user32.NewProc("PostMessageW")
	// NewCallback の割り当ては解放されないため試行間で共有する。
	closeWindow = syscall.NewCallback(func(hwnd, target uintptr) uintptr {
		var pid uint32
		windowPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if uintptr(pid) == target {
			if ok, _, _ := visible.Call(hwnd); ok != 0 {
				const wmClose = 0x0010
				if sent, _, _ := postMessage.Call(hwnd, wmClose, 0, 0); sent != 0 {
					return 0
				}
			}
		}
		return 1
	})
)

func requestClose(proc *os.Process) error {
	// コールバックは WM_CLOSE を送信できた時だけ列挙を打ち切る。
	result, _, _ := enumWindows.Call(closeWindow, uintptr(proc.Pid))
	if result != 0 {
		return errors.New("Unity のウィンドウに WM_CLOSE を送信できません")
	}
	return nil
}
