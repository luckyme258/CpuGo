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
//
// 内部持有的 buf / procs / cur / prev 全部跨帧复用：一次刷新要读
// 180 个进程，缓冲一兆出头，每帧扔掉再捡回来纯粹是给 GC 添活。
// 注意 cur 与 prev 是两张独立的表并逐帧交换，不能省成一张。
type Sampler struct {
	buf     []byte
	procs   []Process
	cur     map[uint32]uint64
	prev    map[uint32]uint64
	prevAt  time.Time
	started bool
}

// NewSampler 创建采样器。首次 Sample 只建立基准。
func NewSampler() *Sampler { return &Sampler{} }

// Sample 采集一次并计算差值。
//
// 返回的 Rows 每帧新分配、由调用方独占，不与采样器内部状态共享底层数组 ——
// 本方法常在后台 goroutine 里跑，界面线程正在读上一帧的结果。
func (s *Sampler) Sample() (Result, error) {
	procs, buf, err := SnapshotInto(s.buf, s.procs)
	if err != nil {
		return Result{}, err
	}
	s.buf, s.procs = buf, procs

	mem, err := ReadMemory()
	if err != nil {
		return Result{}, err
	}

	now := time.Now()
	res := Result{At: now, Memory: mem, First: !s.started}
	// 磁盘与网络共用一个 PDH 查询，一次 Collect 拿齐三个计数器。
	res.DiskRead, res.DiskWrite, res.Net, res.DiskOK, res.NetOK = Rates()

	if s.cur == nil {
		s.cur = make(map[uint32]uint64, len(procs))
		s.prev = make(map[uint32]uint64, len(procs))
	}
	clear(s.cur)
	for _, p := range procs {
		s.cur[p.PID] = p.CPUTime
	}

	if !s.started {
		res.Rows = make([]Row, len(procs))
		for i, p := range procs {
			res.Rows[i] = Row{Process: p}
		}
		s.prev, s.cur = s.cur, s.prev
		s.prevAt, s.started = now, true
		return res, nil
	}

	res.Interval = now.Sub(s.prevAt)

	var total, idle uint64
	for pid, t := range s.cur {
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

	res.Rows = make([]Row, len(procs))
	for i, p := range procs {
		row := Row{Process: p}
		if prev, ok := s.prev[p.PID]; ok && p.CPUTime >= prev && total > 0 {
			row.CPUPercent = float64(p.CPUTime-prev) / float64(total) * 100
		}
		if mem.TotalPhys > 0 {
			row.MemPercent = float64(p.WorkingSet) / float64(mem.TotalPhys) * 100
		}
		res.Rows[i] = row
	}

	s.prev, s.cur = s.cur, s.prev
	s.prevAt = now
	return res, nil
}

// IsAdmin 判断当前进程是否已提权，用于界面决定是否提示"以管理员重启"。
func IsAdmin() bool {
	shell32 := syscall.NewLazyDLL("shell32.dll")
	proc := shell32.NewProc("IsUserAnAdmin")
	ok, _, _ := proc.Call()
	return ok != 0
}
