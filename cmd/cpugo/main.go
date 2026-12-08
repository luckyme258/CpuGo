// Command cpugo 是 CpuGo 的主程序：进程表格 + 定时刷新 + 结束进程。
//
// 范围刻意收紧：看进程、看整机 CPU/内存/磁盘、结束进程。不做服务页、
// 启动项、连接、历史；撞到权限墙时用「以管理员身份重启」自己拉自己一次。
//
// 界面对齐上游 Argus 的规格，见 docs/UI规格.md：
// 48 标题栏 / 40 页面栏 / 128 概况带 / 双行表头 / 40 行高 / 36 状态栏。
package main

import (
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

// app 是界面的全部状态，只在 UI 线程读写。
type app struct {
	theme *ui.Theme
	list  ui.ListState
	sel   int // rows 的下标，-1 表示没选

	all   []collect.Row // 排好序的全量
	rows  []collect.Row // 搜索过滤后的可见行
	query string

	cpu       float64
	mem       collect.Memory
	diskRead  float64
	diskWrite float64
	diskOK    bool
	net       float64
	netOK     bool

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
	paths   map[uint32]string
	bitmaps map[string]*ui.Bitmap
	asking  bool // 「结束进程」确认框是否打开

	pendingPID  uint32
	pendingName string
}

func newApp() *app {
	return &app{
		theme:   appTheme(),
		sel:     -1,
		paths:   make(map[uint32]string),
		bitmaps: make(map[string]*ui.Bitmap),
	}
}

// icon 返回进程的 16×16 图标，没有就返回 nil（界面画一个等宽空格子）。
// 只在第一次见到某个 PID 时问系统，路径为空表示问过但拿不到。
func (s *app) icon(pid uint32) *ui.Bitmap {
	path, seen := s.paths[pid]
	if !seen {
		p, err := collect.ImagePath(pid)
		if err != nil {
			s.paths[pid] = ""
			return nil
		}
		s.paths[pid] = p
		path = p
	}
	if path == "" {
		return nil
	}
	if b, ok := s.bitmaps[path]; ok {
		return b
	}
	img, err := icons.Extract(path)
	if err != nil {
		s.bitmaps[path] = nil // 记下"这个路径没图标"，别每帧再试
		return nil
	}
	b := ui.NewBitmap(img)
	s.bitmaps[path] = b
	return b
}

// apply 用一次新采样替换数据：保持 CPU 降序，并把整机读数推入曲线。
func (s *app) apply(res collect.Result) {
	rows := res.Rows
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CPUPercent != rows[j].CPUPercent {
			return rows[i].CPUPercent > rows[j].CPUPercent
		}
		if rows[i].WorkingSet != rows[j].WorkingSet {
			return rows[i].WorkingSet > rows[j].WorkingSet
		}
		return rows[i].PID < rows[j].PID
	})

	// 选中项按 PID 跟随，避免重排后选中跳行。
	var keep uint32
	if s.sel >= 0 && s.sel < len(s.rows) {
		keep = s.rows[s.sel].PID
	}

	s.all = rows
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
	// 首帧替用户选中第一行（CPU 最高），省得开局是空的没着没落。
	if !s.picked && len(s.rows) > 0 {
		s.sel, s.picked = 0, true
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

// totals 汇总底栏要显示的总线程与总句柄数。
func (s *app) totals() (threads, handles uint32) {
	for _, r := range s.all {
		threads += r.Threads
		handles += r.Handles
	}
	return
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
func (s *app) doKill() {
	if s.pendingPID == 0 {
		return
	}
	pid, name := s.pendingPID, s.pendingName
	s.pendingPID, s.pendingName = 0, ""
	if err := collect.Kill(pid); err != nil {
		s.status = fmt.Sprintf("结束 %s (%d) 失败：%v", name, pid, err)
		return
	}
	s.status = fmt.Sprintf("已结束 %s (%d)", name, pid)
	s.sel = -1
}

func main() {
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
