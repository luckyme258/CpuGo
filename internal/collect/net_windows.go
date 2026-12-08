package collect

import (
	"syscall"
	"unsafe"
)

// 整机网络吞吐取自 PDH 的 Network Interface(*) 计数器并按实例求和，
// 与任务管理器「性能 → 以太网」口径接近：一次调用返回全部实例，
// 跳过回环与隧道这些虚拟接口，否则数字会被它们垫高。

var (
	procPdhGetFormattedCounterArrayW = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

// pdhFmtCounterValueItemW 对应 PDH_FMT_COUNTERVALUE_ITEM_W。
type pdhFmtCounterValueItemW struct {
	SzName   *uint16
	FmtValue pdhFmtCounterValue
}

type netQuery struct {
	query, total uintptr
	ready, tried bool
	buf          []byte
}

var netQ netQuery

func (n *netQuery) open() bool {
	if n.tried {
		return n.ready
	}
	n.tried = true

	if r, _, _ := procPdhOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&n.query))); r != 0 {
		return false
	}
	path, err := syscall.UTF16PtrFromString(`\Network Interface(*)\Bytes Total/sec`)
	if err != nil {
		return false
	}
	if r, _, _ := procPdhAddEnglishCounterW.Call(n.query, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&n.total))); r != 0 {
		return false
	}
	procPdhCollectQueryData.Call(n.query) // 速率计数器要两个点才有值
	n.ready = true
	return true
}

// NetworkRate 返回全部物理网卡的收发合计（字节/秒）。
// 没有可用网卡或计数器不可用时 ok 为 false。
func NetworkRate() (float64, bool) {
	if !netQ.open() {
		return 0, false
	}
	if r, _, _ := procPdhCollectQueryData.Call(netQ.query); r != 0 && r != pdhMoreData {
		return 0, false
	}

	var size, count uint32
	procPdhGetFormattedCounterArrayW.Call(netQ.total, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if size == 0 {
		return 0, true // 没有实例：算 0，不当作失败
	}
	if cap(netQ.buf) < int(size) {
		netQ.buf = make([]byte, size)
	}
	netQ.buf = netQ.buf[:size]

	if r, _, _ := procPdhGetFormattedCounterArrayW.Call(netQ.total, pdhFmtDouble,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&netQ.buf[0]))); r != 0 {
		return 0, false
	}

	items := unsafe.Slice((*pdhFmtCounterValueItemW)(unsafe.Pointer(&netQ.buf[0])), int(count))
	var sum float64
	for _, it := range items {
		name := it.SzName
		if name == nil || isVirtualIf(name) {
			continue
		}
		if it.FmtValue.CStatus != 0 || it.FmtValue.DoubleValue < 0 {
			continue
		}
		sum += it.FmtValue.DoubleValue
	}
	return sum, true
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
