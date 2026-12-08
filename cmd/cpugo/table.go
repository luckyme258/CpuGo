package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

const (
	wPID    = 72
	wCPU    = 76
	wMem    = 92
	wPriv   = 92
	wThread = 64
	wHandle = 72
)

// colDef 是一列的静态定义；名称列宽度随窗口变化，其余固定。
type colDef struct {
	title string
	w     float32
	align ui.Align
}

// colDefs 算出当前窗口宽度下的列宽。固定栅格是精细化的前提：
// 数值列宽度不变，5 秒刷新时数字不会左右跳。
func colDefs(w float32) []colDef {
	nameW := w - (wPID + wCPU + wMem + wPriv + wThread + wHandle) - 32
	if nameW < 180 {
		nameW = 180
	}
	return []colDef{
		{"名称", nameW, ui.Start},
		{"PID", wPID, ui.End},
		{"CPU", wCPU, ui.End},
		{"内存", wMem, ui.End},
		{"私有", wPriv, ui.End},
		{"线程", wThread, ui.End},
		{"句柄", wHandle, ui.End},
	}
}

// cellRow 是一行单元格的容器：与列表行同一套内边距，保证表头与内容对齐。
// 必须显式 Width + Justify(Start)：默认行会把子项摊开，表头与数据就会各自算出一套列位。
func cellRow(c *ui.Context, w, h float32) ui.Element {
	r := ui.Row(c).Width(w).PaddingX(10).PaddingY(3).AlignItems(ui.Center).Justify(ui.Start)
	if h > 0 {
		r.Height(h)
	}
	return r
}

// label 画一个按列宽对齐的文本格；数值列右对齐并用等宽字形。
func label(c *ui.Context, text string, d colDef, color ui.Color, size float32, weight int, monospaced bool) {
	ui.Row(c).Width(d.w).Justify(d.align).AlignItems(ui.Center).Children(func() {
		t := ui.Text(c, text).FontSize(size).FontWeight(weight).TextColor(color).SingleLine()
		if monospaced {
			t.Font(mono)
		}
		if d.align == ui.End {
			t.PaddingX(4).Truncated()
		}
	})
}

// tableHead 是双行表头：上行列名，下行整机汇总（与任务管理器的表头同构）。
func (s *app) tableHead(c *ui.Context) {
	w, _ := c.Size()
	defs := colDefs(w)

	threads, handles := s.totals()
	usedGB := float64(s.mem.TotalPhys-s.mem.AvailPhys) / (1 << 30)

	sum := []string{
		"",
		"—",
		fmt.Sprintf("%.0f%%", s.cpu),
		fmt.Sprintf("%.0f%%", s.mem.LoadPct),
		fmt.Sprintf("%.1f GB", usedGB),
		thousands(int(threads)),
		thousands(int(handles)),
	}

	ui.Column(c).Children(func() {
		// 上行：列名；名称列前带进程数。
		cellRow(c, w, hHead).Children(func() {
			for i, d := range defs {
				t := d.title
				if i == 0 {
					t = fmt.Sprintf("%d 个进程", len(s.rows))
				}
				label(c, t, d, colInk3, fsSmall, 400, false)
			}
		})

		// 下行：整机汇总，底部一条 1px 分隔线。
		cellRow(c, w, hHead).DrawOver(underline).Children(func() {
			for i, d := range defs {
				mono := i > 0
				label(c, sum[i], d, colInk, fsBody, 500, mono)
			}
		})
	})
}

// underline 在表头底部画 1px 分隔线。
func underline(p *ui.Painter, r ui.Rect) {
	p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, colStroke, 0)
}

// table 是进程列表本体。用 List 而不是 Table：Table 自带单行表头，
// 与我们的双行表头会重复，而且列宽由它自管，对不齐。
func (s *app) table(c *ui.Context) {
	w, _ := c.Size()
	defs := colDefs(w)

	s.list.Key = func(row int) any { return s.rows[row].PID }
	s.list.RowHeight = hRow
	s.list.KeepOffset = true
	s.list.Selected = &s.sel
	s.list.SelectionColor = colSel
	s.list.SelectionTextColor = colInk

	ui.List(c, &s.list, len(s.rows), func(i int) {
		r := s.rows[i]
		cellRow(c, w, 0).Children(func() {
			// 名称
			name := r.Name
			if name == "" {
				name = "(System Idle)"
			}
			ui.Row(c).Width(defs[0].w).AlignItems(ui.Center).Gap(8).Children(func() {
				if bmp := s.icon(r.PID); bmp != nil {
					ui.Image(c, bmp).Width(16).Height(16)
				} else {
					// 没有图标时留同样的宽度，名称列才不会跳。
					ui.Box(c).Width(16).Height(16)
				}
				ui.Text(c, name).FontSize(fsBody).TextColor(colInk).SingleLine().Truncated()
			})

			// PID
			numCell(c, fmt.Sprintf("%d", r.PID), defs[1], 0)

			// CPU（热度底色）
			cpu := "0"
			if r.CPUPercent >= 0.05 {
				cpu = fmt.Sprintf("%.1f", r.CPUPercent)
			}
			numCell(c, cpu, defs[2], heatPct(r.CPUPercent))

			// 内存
			numCell(c, fmt.Sprintf("%.1f MB", float64(r.WorkingSet)/(1<<20)), defs[3], heatMem(r.WorkingSet))

			// 私有
			numCell(c, fmt.Sprintf("%.1f MB", float64(r.PrivateBytes)/(1<<20)), defs[4], 0)

			// 线程、句柄
			numCell(c, fmt.Sprintf("%d", r.Threads), defs[5], 0)
			numCell(c, thousands(int(r.Handles)), defs[6], 0)
		})
	}).Grow(1)
}

// numCell 画一个数值格：右对齐，heat > 0 时只给文字那一小块铺热度底色。
// 所有数字都带 4px 内边距，有没有热度底都不会改变右边缘，刷新时不抖。
func numCell(c *ui.Context, text string, d colDef, heat float32) {
	ui.Row(c).Width(d.w).Justify(ui.End).AlignItems(ui.Center).Children(func() {
		t := ui.Text(c, text).Font(mono).FontSize(fsBody).TextColor(colInk).SingleLine().PaddingX(4)
		if heat > 0 {
			t.Radius(3).Background(colHeat.Alpha(heat))
		}
	})
}

// heatPct 把百分比映射成热度不透明度：1% 起，40% 满（0.42）。
func heatPct(v float64) float32 {
	if v < 1 {
		return 0
	}
	a := (v - 1) / 39 * 0.42
	if a > 0.42 {
		a = 0.42
	}
	return float32(a)
}

// heatMem 把内存映射成热度：200MB 起，2GB 满。
func heatMem(bytes uint64) float32 {
	const lo, hi = 200 << 20, 2 << 30
	if bytes < lo {
		return 0
	}
	a := float64(bytes-lo) / float64(hi-lo) * 0.42
	if a > 0.42 {
		a = 0.42
	}
	return float32(a)
}
