package collect

import (
	"syscall"
	"time"
	"unsafe"
)

// memoryStatusEx 对应 MEMORYSTATUSEX。
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")

// Memory 是整机内存状态。
type Memory struct {
	TotalPhys uint64
	AvailPhys uint64
	LoadPct   float64 // 0-100，任务管理器"内存"页的口径
}

// ReadMemory 读取整机内存。
func ReadMemory() (Memory, error) {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	ok, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	if ok == 0 {
		return Memory{}, err
	}
	return Memory{
		TotalPhys: m.TotalPhys,
		AvailPhys: m.AvailPhys,
		LoadPct:   float64(m.MemoryLoad),
	}, nil
}

// Row 是一行采样结果，可直接喂给界面。
type Row struct {
	Process
	CPUPercent float64 // 相对整机（所有核心合计 = 100%）
	MemPercent float64 // 相对物理内存
}

// Result 是一次采样的完整结果。
type Result struct {
	At       time.Time
	Interval time.Duration
	CPU      float64 // 整机 CPU 占用 0-100
	Memory   Memory
	Rows     []Row
	First    bool // 首次采样没有基准，CPU 列全为 0

	// 整机磁盘读写速率，字节/秒；DiskOK 为 false 表示计数器不可用。
	DiskRead, DiskWrite float64
	DiskOK              bool

	// 整机网络吞吐，字节/秒；NetOK 为 false 表示计数器不可用。
	Net   float64
	NetOK bool
}

// Sampler 保存上一次快照，用差值算区间占用。
//
// 计算口径与任务管理器一致：所有进程（含 PID 0 的空闲时间）的
// CPU 时间增量之和等于「间隔 × 核心数」，进程占比 = 自身增量 / 总和。
// 这样得到的百分比天然是按核心数归一化过的整机占比。
type Sampler struct {
	prev    map[uint32]uint64
	prevAt  time.Time
	started bool
}

// NewSampler 创建采样器。首次 Sample 只建立基准。
func NewSampler() *Sampler { return &Sampler{} }

// Sample 采集一次并计算差值。
func (s *Sampler) Sample() (Result, error) {
	procs, err := Snapshot()
	if err != nil {
		return Result{}, err
	}
	mem, err := ReadMemory()
	if err != nil {
		return Result{}, err
	}

	now := time.Now()
	res := Result{At: now, Memory: mem, First: !s.started}
	res.DiskRead, res.DiskWrite, res.DiskOK = DiskRates()
	res.Net, res.NetOK = NetworkRate()

	cur := make(map[uint32]uint64, len(procs))
	for _, p := range procs {
		cur[p.PID] = p.CPUTime
	}

	if !s.started {
		s.prev, s.prevAt, s.started = cur, now, true
		res.Rows = make([]Row, 0, len(procs))
		for _, p := range procs {
			res.Rows = append(res.Rows, Row{Process: p})
		}
		return res, nil
	}

	res.Interval = now.Sub(s.prevAt)

	var total, idle uint64
	for pid, t := range cur {
		prev, ok := s.prev[pid]
		if !ok || t < prev {
			continue // 新进程：本区间不给占比，避免凭空跳一个高值
		}
		d := t - prev
		total += d
		if pid == 0 {
			idle = d
		}
	}

	if total > 0 {
		res.CPU = float64(total-idle) / float64(total) * 100
	}

	res.Rows = make([]Row, 0, len(procs))
	for _, p := range procs {
		row := Row{Process: p}
		if prev, ok := s.prev[p.PID]; ok && p.CPUTime >= prev && total > 0 {
			row.CPUPercent = float64(p.CPUTime-prev) / float64(total) * 100
		}
		if mem.TotalPhys > 0 {
			row.MemPercent = float64(p.WorkingSet) / float64(mem.TotalPhys) * 100
		}
		res.Rows = append(res.Rows, row)
	}

	s.prev, s.prevAt = cur, now
	return res, nil
}

// IsAdmin 判断当前进程是否已提权，用于界面决定是否提示"以管理员重启"。
func IsAdmin() bool {
	shell32 := syscall.NewLazyDLL("shell32.dll")
	proc := shell32.NewProc("IsUserAnAdmin")
	ok, _, _ := proc.Call()
	return ok != 0
}
