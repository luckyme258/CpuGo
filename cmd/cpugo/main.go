// Command cpugo 是 CpuGo 的主程序：进程表格 + 定时刷新 + 结束进程。
//
// 范围刻意收紧：看进程、看 CPU/内存、结束进程。不做服务页、图表、
// 提权服务；撞到权限墙时用「以管理员身份重启」自己拉自己一次。
package main

import (
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/luckyme258/CpuGo/internal/collect"
	"github.com/luckyme258/CpuGo/internal/elevate"
)

const refreshInterval = 5 * time.Second

// app 是界面的全部状态，只在 UI 线程读写。
type app struct {
	rows    []collect.Row
	list    ui.ListState
	sel     int // rows 的下标，-1 表示没选
	cpu     float64
	mem     collect.Memory
	status  string // 顶部提示，如结束进程的结果
	updated time.Time
	err     error
}

func newApp() *app {
	return &app{sel: -1}
}

// apply 用一次新采样替换行数据，保持 CPU 降序。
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
	s.rows, s.cpu, s.mem, s.updated = rows, res.CPU, res.Memory, res.At
	if s.sel >= len(rows) {
		s.sel = -1
	}
}

func (s *app) view(c *ui.Context) {
	t := c.Theme()

	s.toolbar(c, t)
	if s.err != nil {
		ui.Text(c, "采集失败："+s.err.Error()).FontSize(12).TextColor(t.TextMuted)
	}
	s.table(c)
	s.footer(c, t)
}

func (s *app) toolbar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(12).Children(func() {
		ui.Textf(c, "CPU %.1f%%", s.cpu).FontSize(13).Bold()
		ui.Textf(c, "内存 %.1f%%  %.1f/%.1f GB", s.mem.LoadPct,
			float64(s.mem.TotalPhys-s.mem.AvailPhys)/(1<<30),
			float64(s.mem.TotalPhys)/(1<<30)).FontSize(13)
		ui.Textf(c, "%d 个进程", len(s.rows)).FontSize(13).TextColor(t.TextMuted)

		if ui.Button(c.Key("kill"), "结束进程").Disabled(s.sel < 0).Clicked() {
			s.killSelected()
		}
		if !elevate.IsAdmin() && ui.Button(c.Key("elevate"), "以管理员身份重启").Clicked() {
			if err := elevate.Relaunch(); err != nil {
				s.status = "提权失败：" + err.Error()
			}
		}
		if s.status != "" {
			ui.Text(c, s.status).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (s *app) table(c *ui.Context) {
	cols := []ui.TableColumn{
		{Title: "名称", ID: "name", Sortable: true},
		{Title: "PID", ID: "pid", Width: 80, Align: ui.End, Sortable: true},
		{Title: "CPU%", ID: "cpu", Width: 80, Align: ui.End, Sortable: true},
		{Title: "内存 MB", ID: "ws", Width: 96, Align: ui.End, Sortable: true},
		{Title: "私有 MB", ID: "priv", Width: 96, Align: ui.End, Sortable: true},
		{Title: "线程", ID: "threads", Width: 64, Align: ui.End, Sortable: true},
		{Title: "句柄", ID: "handles", Width: 64, Align: ui.End, Sortable: true},
	}

	// Key 让行状态跟着 PID 走；KeepOffset 让每 5 秒重新排序时视口不跳。
	s.list.Key = func(row int) any { return s.rows[row].PID }
	s.list.KeepOffset = true
	s.list.Selected = &s.sel

	ui.Table(c, &s.list, cols, len(s.rows), func(row, col int) {
		r := s.rows[row]
		switch col {
		case 0:
			name := r.Name
			if name == "" {
				name = "(System Idle)"
			}
			ui.Text(c, name).SingleLine()
		case 1:
			ui.Textf(c, "%d", r.PID)
		case 2:
			if r.CPUPercent >= 0.05 {
				ui.Textf(c, "%.1f", r.CPUPercent)
			} else {
				ui.Text(c, "0")
			}
		case 3:
			ui.Textf(c, "%.1f", float64(r.WorkingSet)/(1<<20))
		case 4:
			ui.Textf(c, "%.1f", float64(r.PrivateBytes)/(1<<20))
		case 5:
			ui.Textf(c, "%d", r.Threads)
		case 6:
			ui.Textf(c, "%d", r.Handles)
		}
	}).Grow(1)
}

func (s *app) footer(c *ui.Context, t *ui.Theme) {
	text := fmt.Sprintf("每 %.0f 秒刷新", refreshInterval.Seconds())
	if !s.updated.IsZero() {
		text = fmt.Sprintf("每 %.0f 秒刷新 · 上次 %s", refreshInterval.Seconds(), s.updated.Format("15:04:05"))
	}
	if !elevate.IsAdmin() {
		text += " · 标准权限（结束管理员进程需提权）"
	}
	ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
}

func (s *app) killSelected() {
	if s.sel < 0 || s.sel >= len(s.rows) {
		return
	}
	r := s.rows[s.sel]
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
	if _, err := sampler.Sample(); err != nil { // 建立基准，首帧 CPU 全 0
		a.err = err
	}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:   "CpuGo",
			Width:   900,
			Height:  600,
			Content: ui.View(a.view),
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
					a.err, a.status = nil, ""
					a.apply(res)
				})
			}
		}()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}