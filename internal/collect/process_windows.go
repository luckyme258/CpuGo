// Package collect 采集 Windows 系统信息。
//
// 只覆盖 CpuGo 需要的两项：进程快照（CPU 时间、内存）与结束进程。
// 数据源为 ntdll!NtQuerySystemInformation(SystemProcessInformation)，
// 与任务管理器同源，标准用户权限即可获得全系统视图。
package collect

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	systemProcessInformation              = 5
	systemProcessorPerformanceInformation = 8
	statusInfoLengthMismatch              = 0xC0000004
	processTerminate                      = 0x0001
	processQueryLimitedInfo               = 0x1000
)

var (
	ntdll                          = syscall.NewLazyDLL("ntdll.dll")
	procNtQuerySystemInformation   = ntdll.NewProc("NtQuerySystemInformation")
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procTerminateProcess           = kernel32.NewProc("TerminateProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

// ImagePath 返回进程映像的完整路径，用于取图标。
//
// 与 Snapshot 走两套接口：NT 那边只给 NT 设备路径（\Device\HarddiskVolume3\…），
// 换成 Win32 路径还要反查卷映射；QueryFullProcessImageName 直接给
// C:\… 形式。它需要 PROCESS_QUERY_LIMITED_INFORMATION，系统进程
// （PID 0/4）和更高完整性级别的进程会拒绝，调用方按失败处理即可。
func ImagePath(pid uint32) (string, error) {
	h, _, err := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return "", fmt.Errorf("打开进程 %d 失败: %w", pid, err)
	}
	defer procCloseHandle.Call(h)

	buf := make([]uint16, syscall.MAX_LONG_PATH)
	size := uint32(len(buf))
	ok, _, callErr := procQueryFullProcessImageNameW.Call(
		h, 0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if ok == 0 {
		return "", fmt.Errorf("取进程 %d 路径失败: %w", pid, callErr)
	}
	return syscall.UTF16ToString(buf[:size]), nil
}

// unicodeString 对应 UNICODE_STRING，64 位下占 16 字节。
type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *uint16
}

// systemProcessInfo 是 SYSTEM_PROCESS_INFORMATION 的头部。
// 只声明到需要的字段为止；NextEntryOffset 用来走链表，
// 其余尾部字段（I/O 计数等）不读，结构体本身不参与长度校验，
// 所以这里截断是安全的。
type systemProcessInfo struct {
	NextEntryOffset              uint32
	NumberOfThreads              uint32
	WorkingSetPrivateSize        int64
	HardFaultCount               uint32
	NumberOfThreadsHighWatermark uint32
	CycleTime                    uint64
	CreateTime                   int64
	UserTime                     int64
	KernelTime                   int64
	ImageName                    unicodeString
	BasePriority                 int32
	UniqueProcessID              uintptr
	InheritedFromUniqueProcessID uintptr
	HandleCount                  uint32
	SessionID                    uint32
	UniqueProcessKey             uintptr
	PeakVirtualSize              uintptr
	VirtualSize                  uintptr
	PageFaultCount               uint32
	PeakWorkingSetSize           uintptr
	WorkingSetSize               uintptr
	QuotaPeakPagedPoolUsage      uintptr
	QuotaPagedPoolUsage          uintptr
	QuotaPeakNonPagedPoolUsage   uintptr
	QuotaNonPagedPoolUsage       uintptr
	PagefileUsage                uintptr
	PeakPagefileUsage            uintptr
	PrivatePageCount             uintptr
}

// Process 是一行进程数据。
//
// CPUTime 是内核态+用户态的累计时间，单位 100ns，与系统时钟同源，
// 两次采样相减即可得到区间占用。
type Process struct {
	PID          uint32
	Name         string
	Threads      uint32
	Handles      uint32
	CPUTime      uint64 // 100ns
	WorkingSet   uint64 // bytes，含共享页
	PrivateBytes uint64 // bytes，提交大小
	CreatedAt    int64  // 创建时间（1601 起的 100ns），用来识别 PID 复用
}

// processCPU 取累计 CPU 时间（Kernel+User），单位 100ns。
func (p *Process) setCPUTime(user, kernel int64) {
	p.CPUTime = uint64(user + kernel)
}

// Snapshot 返回当前所有进程的原始累计数据。顺序不保证稳定。
//
// 一次性调用版本，内部每次新分配缓冲；循环采样的调用方应改用 SnapshotInto
// 自己持有缓冲，避免每帧扔掉一兆字节。
func Snapshot() ([]Process, error) {
	out, _, err := SnapshotInto(nil, nil)
	return out, err
}

// SnapshotInto 是 Snapshot 的复用版本：buf 与 dst 的底层空间会被就地重用，
// 返回值是本次填充的结果与（可能扩容过的）缓冲，调用方存下来下次传回即可。
//
// 缓冲按 1 MB 起，180 个进程的 SYSTEM_PROCESS_INFORMATION 约 250–400 KB，
// 正常情况下不再触发倍增；真遇到极端进程数才扩一次，扩完立刻被记住。
func SnapshotInto(buf []byte, dst []Process) ([]Process, []byte, error) {
	if cap(buf) < 1<<20 {
		buf = make([]byte, 1<<20)
	}
	buf = buf[:cap(buf)]
	for {
		status, _, _ := procNtQuerySystemInformation.Call(
			uintptr(systemProcessInformation),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if uint32(status) == statusInfoLengthMismatch {
			if len(buf) >= 64<<20 {
				return nil, buf, fmt.Errorf("进程信息缓冲区超过 64MB，仍有未读完的数据")
			}
			buf = make([]byte, len(buf)*2)
			continue
		}
		if status != 0 {
			return nil, buf, fmt.Errorf("NtQuerySystemInformation 失败: 0x%X", uint32(status))
		}
		break
	}

	out := dst[:0]
	offset := 0
	for {
		spi := (*systemProcessInfo)(unsafe.Pointer(&buf[offset]))
		p := Process{
			PID:          uint32(spi.UniqueProcessID),
			Threads:      spi.NumberOfThreads,
			Handles:      spi.HandleCount,
			WorkingSet:   uint64(spi.WorkingSetSize),
			PrivateBytes: uint64(spi.PrivatePageCount),
			CreatedAt:    spi.CreateTime,
		}
		p.setCPUTime(spi.UserTime, spi.KernelTime)
		p.Name = imageName(spi.ImageName)
		out = append(out, p)

		if spi.NextEntryOffset == 0 {
			break
		}
		offset += int(spi.NextEntryOffset)
		if offset >= len(buf) {
			return nil, buf, fmt.Errorf("进程链表越界：offset=%d len=%d", offset, len(buf))
		}
	}
	return out, buf, nil
}

// imageName 把 NT 路径转成可显示的名字，保留路径以便界面上做悬浮提示。
func imageName(us unicodeString) string {
	if us.Buffer == nil || us.Length == 0 {
		return ""
	}
	n := int(us.Length / 2)
	raw := unsafe.Slice(us.Buffer, n)
	path := syscall.UTF16ToString(raw)
	// \Device\HarddiskVolume3\Windows\... → 去掉前缀后取末段
	if base := filepath.Base(strings.ReplaceAll(path, `\`, `\`)); base != "" && base != "." {
		return base
	}
	return path
}

// ErrAccessDenied 表示权限不够（进程属于其他用户、更高完整性级别，
// 或本身是受保护进程）。界面据此决定是提示提权还是直接说不许。
var ErrAccessDenied = errors.New("权限不足")

// Kill 结束指定进程。对更高完整性级别的进程会返回 ErrAccessDenied。
func Kill(pid uint32) error {
	h, _, err := procOpenProcess.Call(processTerminate, 0, uintptr(pid))
	if h == 0 {
		if isAccessDenied(err) {
			return fmt.Errorf("打开进程 %d: %w", pid, ErrAccessDenied)
		}
		return fmt.Errorf("打开进程 %d 失败: %w", pid, err)
	}
	defer procCloseHandle.Call(h)
	ok, _, callErr := procTerminateProcess.Call(h, 1)
	if ok == 0 {
		if isAccessDenied(callErr) {
			return fmt.Errorf("结束进程 %d: %w", pid, ErrAccessDenied)
		}
		return fmt.Errorf("结束进程 %d 失败: %w", pid, callErr)
	}
	return nil
}

func isAccessDenied(err error) bool {
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) ||
		errors.Is(err, syscall.ERROR_PRIVILEGE_NOT_HELD)
}
