package collect

import (
	"fmt"
	"syscall"
	"unsafe"
)

// 整机磁盘读写速率取自 PDH 的 PhysicalDisk(_Total) 计数器，
// 与任务管理器「性能 → 磁盘」同源。只开一次查询，之后每次采样取当前值，
// 所以单次调用拿到的是「自上次采集以来的平均速率」。
var (
	pdh                             = syscall.NewLazyDLL("pdh.dll")
	procPdhOpenQueryW               = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounterW       = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData         = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedCounterValue = pdh.NewProc("PdhGetFormattedCounterValue")
)

const (
	pdhFmtDouble = 0x00000200
	pdhMoreData  = 0x800007D2
)

// pdhFmtCounterValue 对应 PDH_FMT_COUNTERVALUE（双精度分支）。
type pdhFmtCounterValue struct {
	CStatus     uint32
	_           uint32
	DoubleValue float64
}

// diskQuery 是复用的 PDH 查询句柄，零值表示尚未建立。
type diskQuery struct {
	query, read, write uintptr
	ready, tried       bool
	lastErr            error
}

var disk diskQuery

func (d *diskQuery) open() bool {
	if d.tried {
		return d.ready
	}
	d.tried = true

	if r, _, _ := procPdhOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&d.query))); r != 0 {
		d.lastErr = fmt.Errorf("PdhOpenQuery 失败: 0x%X", r)
		return false
	}
	for _, c := range []struct {
		path string
		dst  *uintptr
	}{
		{`\PhysicalDisk(_Total)\Disk Read Bytes/sec`, &d.read},
		{`\PhysicalDisk(_Total)\Disk Write Bytes/sec`, &d.write},
	} {
		p, err := syscall.UTF16PtrFromString(c.path)
		if err != nil {
			d.lastErr = err
			return false
		}
		r, _, _ := procPdhAddEnglishCounterW.Call(d.query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(c.dst)))
		if r != 0 {
			d.lastErr = fmt.Errorf("PdhAddCounter %s 失败: 0x%X", c.path, r)
			return false
		}
	}
	// 速率计数器需要两个采样点才有值，这里先打一次底。
	procPdhCollectQueryData.Call(d.query)
	d.ready = true
	return true
}

func (d *diskQuery) value(h uintptr) (float64, bool) {
	var v pdhFmtCounterValue
	r, _, _ := procPdhGetFormattedCounterValue.Call(h, pdhFmtDouble, 0, uintptr(unsafe.Pointer(&v)))
	if r != 0 || v.CStatus != 0 {
		return 0, false
	}
	if v.DoubleValue < 0 {
		return 0, false
	}
	return v.DoubleValue, true
}

// DiskRates 返回整机磁盘读写速率（字节/秒）与是否可用。
// 计数器不可用（例如精简系统没有 PDH 计数器库）时 ok 为 false，
// 界面据此显示"—"而不是 0。
func DiskRates() (read, write float64, ok bool) {
	if !disk.open() {
		return 0, 0, false
	}
	if r, _, _ := procPdhCollectQueryData.Call(disk.query); r != 0 && r != pdhMoreData {
		return 0, 0, false
	}
	rd, okR := disk.value(disk.read)
	wr, okW := disk.value(disk.write)
	if !okR || !okW {
		return 0, 0, false
	}
	return rd, wr, true
}
