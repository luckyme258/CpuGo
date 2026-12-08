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
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/luckyme258/CpuGo/internal/collect"
	"github.com/luckyme258/CpuGo/internal/elevate"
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
}

func newApp() *app {
	return &app{theme: appTheme(), sel: -1}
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

func (s *app) killSelected() {
	if s.sel < 0 || s.sel >= len(s.rows) {
		return
	}
	r := s.rows[s.sel]
	if r.PID == 0 || r.PID == 4 {
		s.status = "系统进程不允许结束：" + r.Name
		return
	}
	if err := collect.Kill(r.PID); err != nil {
		s.status = fmt.Sprintf("结束 %s (%d) 失败：%v", r.Name, r.PID, err)
		return
	}
	s.status = fmt.Sprintf("已结束 %s (%d)", r.Name, r.PID)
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