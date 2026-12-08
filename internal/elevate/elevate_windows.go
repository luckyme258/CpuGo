// Package elevate 处理「以管理员身份重启自己」。
//
// 不做常驻提权服务：需要一次管理员权限时，用 ShellExecuteExW 的 runas
// 动词把当前 exe 再拉一遍，由用户确认一次 UAC。
package elevate

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	shell32            = syscall.NewLazyDLL("shell32.dll")
	procIsUserAnAdmin  = shell32.NewProc("IsUserAnAdmin")
	procShellExecuteEx = shell32.NewProc("ShellExecuteExW")
)

// shellExecuteInfo 对应 SHELLEXECUTEINFOW，只用到前几个字段。
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     uintptr
}

const (
	seeMaskNoCloseProcess = 0x00000040
	swShowNormal          = 1
)

// IsAdmin 报告当前进程是否已带管理员令牌。
func IsAdmin() bool {
	ok, _, _ := procIsUserAnAdmin.Call()
	return ok != 0
}

// Relaunch 以管理员身份启动一个新的自己。
//
// 用户取消 UAC 时返回错误（ERROR_CANCELLED），调用方提示即可，不影响当前窗口。
func Relaunch() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, err := syscall.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}

	var info shellExecuteInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	info.fMask = seeMaskNoCloseProcess
	info.lpVerb = verb
	info.lpFile = file
	info.nShow = swShowNormal

	ok, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if callErr == syscall.Errno(0) {
			return errors.New("ShellExecuteExW 失败")
		}
		return callErr
	}
	return nil
}
