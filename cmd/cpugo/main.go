// Command cpugo 是 CpuGo 的主程序：进程表格 + 定时刷新 + 结束进程。
//
// 范围刻意收紧：看进程、看整机 CPU/内存/磁盘、结束进程。不做服务页、
// 启动项、连接、历史；撞到权限墙时用「以管理员身份重启」自己拉自己一次。
//
// 界面对齐上游 Argus 的规格，见 docs/UI规格.md：
// 48 标题栏 / 40 页面栏 / 128 概况带 / 双行表头 / 40 行高 / 36 状态栏。
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/luckyme258/CpuGo/internal/collect"
	"github.com/luckyme258/CpuGo/internal/elevate"
	"github.com/luckyme258/CpuGo/internal/icons"
)

const (
	refreshInterval = 5 * time.Second
	histLen         = 60 // 曲线保留的点数（60 × 5s = 5 分钟）
)

// sortKey 是可排序的列。默认按 CPU 降序——用户要的就是"吃 CPU 的排前面"。
type sortKey int

const (
	sortCPU sortKey = iota
	sortPID
	sortName
	sortMem
	sortPrivate
	sortThreads
	sortHandles
)

// label 是状态栏用的列名。
func (k sortKey) label() string {
	switch k {
	case sortPID:
		return "PID"
	case sortName:
		return "名称"
	case sortMem:
		return "内存"
	case sortPrivate:
		return "私有内存"
	case sortThreads:
		return "线程"
	case sortHandles:
		return "句柄"
	default:
		return "CPU"
	}
}

// pidPath 是 PID → 可执行文件路径的缓存项。
// born 存的是进程创建时间，PID 被复用时它会对不上，于是重查路径。
type pidPath struct {
	path string
	born int64
	used time.Time
}

// cachedIcon 是一张按路径缓存的图标，used 用于回收。
type cachedIcon struct {
	bmp  *ui.Bitmap
	used time.Time
}

const iconTTL = 10 * time.Minute

// app 是界面的全部状态，只在 UI 线程读写。
type app struct {
	theme *ui.Theme
	list  ui.ListState
	sel   int // rows 的下标，-1 表示没选

	sortBy   sortKey
	sortDesc bool

	last  collect.Result // 最近一次采样，改排序时用它立刻重排，不必等 5 秒
	all   []collect.Row  // 排好序的全量
	rows  []collect.Row  // 搜索过滤后的可见行
	query string

	cpu       float64
	mem       collect.Memory
	diskRead  float64
	diskWrite float64
	diskOK    bool
	net       float64
	netOK     bool

	// 全量行的汇总，rebuild 时算一次；表头与状态栏都读这两个字段，
	// 不在绘制路径里各遍历一遍。
	totThreads uint32
	totHandles uint32

	histCPU  []float64
	histMem  []float64
	histDisk []float64
	histNet  []float64

	status  string
	updated time.Time
	err     error
	picked  bool // 首帧是否已经替用户选好第一行

	// 图标缓存：PID → exe 路径，路径 → 位图。第一次看到某个进程时
	// 问一次系统，之后每帧只查表；失败也记下来，避免每帧重复撞墙。
	// 两边都带最后使用时间，长时间运行后回收，不会无限长。
	paths   map[uint32]pidPath
	bitmaps map[string]cachedIcon
	asking  bool // 「结束进程」确认框是否打开
	// 上次结束进程撞到权限墙：让「以管理员身份重启」按钮亮起来，
	// 下一次操作或提权成功后清掉。
	needElevate bool

	pendingPID  uint32
	pendingName string
}

func newApp() *app {
	return &app{
		theme:    appTheme(),
		sel:      -1,
		sortBy:   sortCPU,
		sortDesc: true,
		paths:    make(map[uint32]pidPath),
		bitmaps:  make(map[string]cachedIcon),
	}
}

// icon 返回进程的 16×16 图标，没有就返回 nil（界面画一个等宽空格子）。
// PID 首次出现或 PID 被别的进程复用时问一次系统，之后只查表。
func (s *app) icon(r collect.Row) *ui.Bitmap {
	now := time.Now()

	e, ok := s.paths[r.PID]
	if !ok || e.born != r.CreatedAt {
		e = pidPath{born: r.CreatedAt}
		if p, err := collect.ImagePath(r.PID); err == nil {
			e.path = p
		}
	}
	e.used = now
	s.paths[r.PID] = e
	if e.path == "" {
		return nil
	}

	ci, ok := s.bitmaps[e.path]
	if !ok {
		img, err := icons.Extract(e.path)
		if err == nil {
			ci.bmp = ui.NewBitmap(img)
		}
		// err != nil 时 bmp 留空，相当于记住"这个路径没有图标"
	}
	ci.used = now
	s.bitmaps[e.path] = ci
	return ci.bmp
}

// pruneIcons 回收 iconTTL 内没被用过的条目。只清缓存不碰数据，
// 被回收的进程下次可见时会重新查一遍路径与图标。
func (s *app) pruneIcons(now time.Time) {
	for pid, e := range s.paths {
		if now.Sub(e.used) > iconTTL {
			delete(s.paths, pid)
		}
	}
	for path, ci := range s.bitmaps {
		if now.Sub(ci.used) > iconTTL {
			delete(s.bitmaps, path)
		}
	}
}

// setSort 处理表头点击：同一列切换升降序，别的列切过去（名称默认升序，
// 数值默认降序），然后拿最近一次采样立刻重排，不用等下一个刷新周期。
func (s *app) setSort(k sortKey) {
	if s.sortBy == k {
		s.sortDesc = !s.sortDesc
	} else {
		s.sortBy = k
		s.sortDesc = k != sortName
	}
	s.status = fmt.Sprintf("按%s%s排序", k.label(), map[bool]string{true: "降序", false: "升序"}[s.sortDesc])
	s.rebuild(s.last.Rows)
}

// apply 吃一次新采样：更新整机读数与曲线，再重排列表。
func (s *app) apply(res collect.Result) {
	s.last = res
	s.cpu, s.mem, s.updated = res.CPU, res.Memory, res.At
	s.diskRead, s.diskWrite, s.diskOK = res.DiskRead, res.DiskWrite, res.DiskOK
	s.net, s.netOK = res.Net, res.NetOK

	s.histCPU = push(s.histCPU, s.cpu)
	s.histMem = push(s.histMem, s.mem.LoadPct)
	disk := float64(0)
	if s.diskOK {
		disk = (s.diskRead + s.diskWrite) / (1 << 20)
	}
	s.histDisk = push(s.histDisk, disk)
	s.histNet = push(s.histNet, s.net/(1<<20))

	s.pruneIcons(res.At)
	s.rebuild(res.Rows)
}

// rebuild 按当前排序键重排并保留选中项。单独拆出来是为了让点表头
// 能立刻重排，而不用再采一次样、也不用往曲线里塞多余的点。
//
// 直接排传入的切片，不再复制一份：采样结果与本帧的 last.Rows 都不被别人
// 持有顺序（界面只按 PID/下标访问），省掉一次 180 行的拷贝。选中项要在
// 排序**之前**按 PID 记下来，因为 rows 与 all 可能共用同一底层数组。
func (s *app) rebuild(rows []collect.Row) {
	var keep uint32
	if s.sel >= 0 && s.sel < len(s.rows) {
		keep = s.rows[s.sel].PID
	}

	s.all = rows
	sort.SliceStable(s.all, func(i, j int) bool { return s.less(s.all[i], s.all[j]) })

	var threads, handles uint32
	for _, r := range s.all {
		threads += r.Threads
		handles += r.Handles
	}
	s.totThreads, s.totHandles = threads, handles

	s.refilter()

	s.sel = -1
	if keep != 0 {
		for i, r := range s.rows {
			if r.PID == keep {
				s.sel = i
				break
			}
		}
	}
	// 首帧替用户选中第一行（默认是按 CPU 最高的那条），省得开局空着没着落。
	if !s.picked && len(s.rows) > 0 {
		s.sel, s.picked = 0, true
	}
}

// less 是排序比较。主键相等时退到固定的次序键（CPU 降序 → 内存降序 →
// PID 升序），这样同一批数值相同的行不会每 5 秒换一次位置。
func (s *app) less(a, b collect.Row) bool {
	var c int
	switch s.sortBy {
	case sortName:
		c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		if c == 0 {
			c = strings.Compare(a.Name, b.Name)
		}
	case sortPID:
		c = cmpFloat(float64(a.PID), float64(b.PID))
	case sortMem:
		c = cmpFloat(float64(a.WorkingSet), float64(b.WorkingSet))
	case sortPrivate:
		c = cmpFloat(float64(a.PrivateBytes), float64(b.PrivateBytes))
	case sortThreads:
		c = cmpFloat(float64(a.Threads), float64(b.Threads))
	case sortHandles:
		c = cmpFloat(float64(a.Handles), float64(b.Handles))
	default:
		c = cmpFloat(a.CPUPercent, b.CPUPercent)
	}
	if s.sortDesc {
		c = -c
	}
	if c != 0 {
		return c < 0
	}

	if a.CPUPercent != b.CPUPercent {
		return a.CPUPercent > b.CPUPercent
	}
	if a.WorkingSet != b.WorkingSet {
		return a.WorkingSet > b.WorkingSet
	}
	return a.PID < b.PID
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func push(h []float64, v float64) []float64 {
	h = append(h, v)
	if len(h) > histLen {
		h = h[len(h)-histLen:]
	}
	return h
}

// refilter 按搜索词筛出可见行，匹配名称与 PID。
func (s *app) refilter() {
	q := strings.ToLower(strings.TrimSpace(s.query))
	if q == "" {
		s.rows = s.all
		return
	}
	out := make([]collect.Row, 0, len(s.all))
	for _, r := range s.all {
		if strings.Contains(strings.ToLower(r.Name), q) || strings.Contains(fmt.Sprint(r.PID), q) {
			out = append(out, r)
		}
	}
	s.rows = out
}

func (s *app) view(c *ui.Context) {
	c.SetTheme(s.theme)

	// 确认框是自绘的：AlertDialog 的面板用 theme.Background，我们这套
	// 主题里那是纯黑，浮层会整个融进背景看不见；这里给面板一个不透明
	// 的浅一档底色加一道描边，纯黑主题下才立得起来。
	s.confirmKill(c)

	ui.Column(c).Fill().Children(func() {
		s.titleBar(c)
		s.pageBar(c)
		s.vitals(c)
		s.tableHead(c)
		s.table(c)
		s.statusBar(c)
	})
}

// confirmKill 画「结束进程」的确认框。用打开时记下的 pending 而不是
// 当前选中行——5 秒刷新会重排列表，按 PID 走才不会杀错人。
func (s *app) confirmKill(c *ui.Context) {
	if !s.asking {
		return
	}
	ui.DialogBase(c, &s.asking, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.62))
		panel.Width(400).Padding(20).Radius(10).
			Background(colPanel).Border(1, colStrokeStrong)

		panel.Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, "结束进程？").FontSize(15).FontWeight(600).
					TextColor(colInk).SingleLine()
				ui.Text(c, fmt.Sprintf("确定结束 %s (%d)？\n该进程未保存的数据会丢失。",
					s.pendingName, s.pendingPID)).
					FontSize(fsBody).TextColor(colInk2).Wrap()

				ui.Row(c).Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
					if ui.Button(c, "取消").Clicked() {
						s.asking = false
						s.pendingPID, s.pendingName = 0, ""
					}
					if ui.Button(c, "结束进程").TextColor(colDanger).Clicked() {
						s.asking = false
						s.doKill()
					}
				})
			})
		})
	}).Dismissed()
}

// 只拦真正致命的，像 svchost、explorer 这种任务管理器也不拦的不动。
var protected = map[string]string{
	"system":              "内核",
	"registry":            "注册表",
	"memory compression":  "内存压缩",
	"system idle process": "空闲进程",
	"smss.exe":            "会话管理器",
	"csrss.exe":           "客户端服务器运行时",
	"wininit.exe":         "Windows 启动",
	"winlogon.exe":        "登录进程",
	"services.exe":        "服务控制管理器",
	"lsass.exe":           "本地安全认证",
}

// killSelected 只负责发起：记下目标并打开确认框，真正下手在 doKill。
func (s *app) killSelected() {
	if s.sel < 0 || s.sel >= len(s.rows) {
		s.status = "先在列表里选一个进程"
		return
	}
	r := s.rows[s.sel]
	name := strings.ToLower(r.Name)
	if why, bad := protected[name]; bad {
		s.status = fmt.Sprintf("%s 是%s，不允许结束", r.Name, why)
		return
	}
	if r.PID == 0 || r.PID == 4 {
		s.status = "系统进程不允许结束：" + r.Name
		return
	}
	s.pendingPID, s.pendingName = r.PID, r.Name
	s.asking = true
}

// doKill 在用户点了「结束进程」之后执行，失败原因写进状态栏。
// 权限不足是唯一"有救"的失败：普通权限下去点右上角的提权重启，
// 已经是管理员还失败，说明是 PPL/受保护进程，只能明说不行。
func (s *app) doKill() {
	if s.pendingPID == 0 {
		return
	}
	pid, name := s.pendingPID, s.pendingName
	s.pendingPID, s.pendingName = 0, ""
	s.needElevate = false

	err := collect.Kill(pid)
	switch {
	case err == nil:
		s.status = fmt.Sprintf("已结束 %s (%d)", name, pid)
		s.sel = -1
	case errors.Is(err, collect.ErrAccessDenied) && !isAdmin():
		s.needElevate = true
		s.status = fmt.Sprintf("结束 %s 失败：权限不足，点右侧「以管理员身份重启」", name)
	case errors.Is(err, collect.ErrAccessDenied):
		s.status = fmt.Sprintf("结束 %s 失败：该进程受系统保护，管理员权限也无法结束", name)
	default:
		s.status = fmt.Sprintf("结束 %s (%d) 失败：%v", name, pid, err)
	}
}

func main() {
	// 截图核对"标准权限 + 撞到权限墙"这两种状态用：把提权判断钉成 false。
	// 只有调试时设这个变量，正常运行走真实的 IsUserAnAdmin。
	if os.Getenv("CPGOMOCKADMIN") != "" {
		isAdmin = func() bool { return false }
	}

	a := newApp()
	sampler := collect.NewSampler()
	// 首帧：只建立差值基准，CPU 全为 0，但先让界面有进程列表与内存数字，
	// 否则打开窗口后要空等一个刷新间隔。
	if first, err := sampler.Sample(); err != nil {
		a.err = err
	} else {
		a.apply(first)
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:          "CpuGo",
			Width:          1000,
			Height:         680,
			MinWidth:       360,
			MinHeight:      360,
			UseContentSize: true,
			TitleBarStyle:  mygo.TitleBarHidden, // 自绘标题栏，窗口按钮仍由系统画
			Content:        ui.View(a.view),
		})

		// 调试开关：CPGODEMO=1 时开局就把确认框打开，方便截图验外观，
		// 正常运行时这个环境变量不存在，走不到这里。
		if os.Getenv("CPGODEMO") != "" {
			win.Update(func() {
				if len(a.rows) > 0 {
					a.pendingPID, a.pendingName = a.rows[0].PID, a.rows[0].Name
					a.asking = true
				}
				// CPGODEMO=2 额外模拟"刚才结束进程撞了权限墙"的状态
				if os.Getenv("CPGODEMO") == "2" {
					a.asking = false
					a.needElevate = true
					a.status = "结束 Doubao.exe 失败：权限不足，点右侧「以管理员身份重启」"
				}
			})
		}

		// CPGOSORT=mem|name|pid|priv|threads|handles 直接指定开局排序，
		// 用来截图核对排序结果，省得每次靠鼠标点。
		if v := os.Getenv("CPGOSORT"); v != "" {
			k := sortCPU
			switch v {
			case "mem":
				k = sortMem
			case "name":
				k = sortName
			case "pid":
				k = sortPID
			case "priv":
				k = sortPrivate
			case "threads":
				k = sortThreads
			case "handles":
				k = sortHandles
			}
			win.Update(func() {
				a.sortBy, a.sortDesc = k, k != sortName
				a.rebuild(a.last.Rows)
			})
		}

		go func() {
			ticker := time.NewTicker(refreshInterval)
			defer ticker.Stop()
			for range ticker.C {
				res, err := sampler.Sample()
				win.Update(func() {
					if err != nil {
						a.err = err
						return
					}
					a.err = nil
					a.apply(res)
				})
			}
		}()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// 提权按钮在非管理员时出现。
var isAdmin = elevate.IsAdmin
