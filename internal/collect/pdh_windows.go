package collect

import (
	"fmt"
	"syscall"
	"unsafe"
)

// 整机速率取自 PDH：磁盘读写用 PhysicalDisk(_Total)，网络用
// Network Interface(*) 按实例求和。三个计数器挂在**同一个**查询上，
// 每帧只 Collect 一次 —— 一是省两次 syscall 级调用，二是保证磁盘与
// 网络两张卡的曲线时间戳严格同源，不会错位半格。
//
// 与任务管理器同源：性能页的磁盘/以太网读数就是这几个计数器。
var (
	pdh                              = syscall.NewLazyDLL("pdh.dll")
	procPdhOpenQueryW                = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounterW        = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData          = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedCounterValue  = pdh.NewProc("PdhGetFormattedCounterValue")
	procPdhGetFormattedCounterArrayW = pdh.NewProc("PdhGetFormattedCounterArrayW")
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

// pdhFmtCounterValueItemW 对应 PDH_FMT_COUNTERVALUE_ITEM_W。
type pdhFmtCounterValueItemW struct {
	SzName   *uint16
	FmtValue pdhFmtCounterValue
}

// ratesQuery 是复用的 PDH 查询句柄，零值表示尚未建立。
type ratesQuery struct {
	query, diskRead, diskWrite, netTotal uintptr
	netBuf                               []byte
	ready, tried                         bool
	lastErr                              error
}

var rates ratesQuery

func (r *ratesQuery) open() bool {
	if r.tried {
		return r.ready
	}
	r.tried = true

	if ret, _, _ := procPdhOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&r.query))); ret != 0 {
		r.lastErr = fmt.Errorf("PdhOpenQuery 失败: 0x%X", ret)
		return false
	}
	for _, c := range []struct {
		path string
		dst  *uintptr
	}{
		{`\PhysicalDisk(_Total)\Disk Read Bytes/sec`, &r.diskRead},
		{`\PhysicalDisk(_Total)\Disk Write Bytes/sec`, &r.diskWrite},
		{`\Network Interface(*)\Bytes Total/sec`, &r.netTotal},
	} {
		p, err := syscall.UTF16PtrFromString(c.path)
		if err != nil {
			r.lastErr = err
			return false
		}
		ret, _, _ := procPdhAddEnglishCounterW.Call(r.query,
			uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(c.dst)))
		if ret != 0 {
			// 网络计数器在某些精简系统上缺失，单独允许失败：
			// 磁盘照常工作，网络让界面显示"—"。这里把 dst 清掉，
			// 取值时按不可用处理。
			if c.path[1] == 'N' {
				*c.dst = 0
				continue
			}
			r.lastErr = fmt.Errorf("PdhAddCounter %s 失败: 0x%X", c.path, ret)
			return false
		}
	}
	// 速率计数器需要两个采样点才有值，这里先打一次底。
	procPdhCollectQueryData.Call(r.query)
	r.ready = true
	return true
}

// value 取单个计数器当前值。
func (r *ratesQuery) value(h uintptr) (float64, bool) {
	if h == 0 {
		return 0, false
	}
	var v pdhFmtCounterValue
	ret, _, _ := procPdhGetFormattedCounterValue.Call(h, pdhFmtDouble, 0,
		uintptr(unsafe.Pointer(&v)))
	if ret != 0 || v.CStatus != 0 || v.DoubleValue < 0 {
		return 0, false
	}
	return v.DoubleValue, true
}

// netValue 把 Network Interface(*) 的全部实例求和，跳过回环与隧道
// 这类不承载真实流量的接口，否则数字会被它们垫高。
func (r *ratesQuery) netValue() (float64, bool) {
	if r.netTotal == 0 {
		return 0, false
	}

	var size, count uint32
	procPdhGetFormattedCounterArrayW.Call(r.netTotal, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if size == 0 {
		return 0, true // 没有实例：算 0，不当作失败
	}
	if cap(r.netBuf) < int(size) {
		r.netBuf = make([]byte, size)
	}
	r.netBuf = r.netBuf[:size]

	if ret, _, _ := procPdhGetFormattedCounterArrayW.Call(r.netTotal, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&r.netBuf[0]))); ret != 0 {
		return 0, false
	}

	items := unsafe.Slice((*pdhFmtCounterValueItemW)(unsafe.Pointer(&r.netBuf[0])), int(count))
	var sum float64
	for _, it := range items {
		if it.SzName == nil || isVirtualIf(it.SzName) {
			continue
		}
		if it.FmtValue.CStatus != 0 || it.FmtValue.DoubleValue < 0 {
			continue
		}
		sum += it.FmtValue.DoubleValue
	}
	return sum, true
}

// Rates 采集一次整机速率：磁盘读写与网络合计，单位字节/秒。
// 计数器不可用（精简系统没有 PDH 计数器库）时对应的 ok 为 false，
// 界面据此显示"—"而不是 0。
func Rates() (read, write, net float64, diskOK, netOK bool) {
	if !rates.open() {
		return 0, 0, 0, false, false
	}
	if ret, _, _ := procPdhCollectQueryData.Call(rates.query); ret != 0 && ret != pdhMoreData {
		return 0, 0, 0, false, false
	}
	rd, okR := rates.value(rates.diskRead)
	wr, okW := rates.value(rates.diskWrite)
	nt, okN := rates.netValue()
	return rd, wr, nt, okR && okW, okN
}

// isVirtualIf 过滤回环、isatap、Teredo 这类不承载真实流量的接口。
func isVirtualIf(name *uint16) bool {
	s := syscall.UTF16ToString(unsafe.Slice(name, 256))
	for _, bad := range []string{"Loopback", "isatap", "Teredo", "Pseudo", "Bluetooth"} {
		if containsFold(s, bad) {
			return true
		}
	}
	return false
}

func containsFold(s, sub string) bool {
	if len(sub) > len(s) {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		ok := true
		for j := 0; j < len(sub); j++ {
			a, b := s[i+j], sub[j]
			if 'A' <= a && a <= 'Z' {
				a += 'a' - 'A'
			}
			if 'A' <= b && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}