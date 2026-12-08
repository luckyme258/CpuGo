package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// vitals 是 128px 的概况带：CPU / 内存 / 磁盘 / 网络四张同样的卡。
// 结构固定：色点 + 名称 + 右上量程；34 号主读数 + 20 号单位；辅助行 + 曲线。
func (s *app) vitals(c *ui.Context) {
	diskSum := (s.diskRead + s.diskWrite) / (1 << 20)
	usedGB := float64(s.mem.TotalPhys-s.mem.AvailPhys) / (1 << 30)
	totalGB := float64(s.mem.TotalPhys) / (1 << 30)

	ui.Row(c).Height(128).Padding(4, gap, 0, gap).Gap(gap).Children(func() {

		// CPU
		s.card(c, colCPU, "CPU", "100%",
			fmt.Sprintf("%.0f", s.cpu), "%",
			fmt.Sprintf("%d 个进程", len(s.all)),
			s.histCPU, 100, false)

		// 内存
		s.card(c, colMem, "内存", fmt.Sprintf("%.1f GB", totalGB),
			fmt.Sprintf("%.1f", usedGB), fmt.Sprintf("/ %.1f GB", totalGB),
			fmt.Sprintf("%.0f%%", s.mem.LoadPct),
			s.histMem, 100, false)

		// 磁盘
		diskFig, diskUnit := "—", ""
		aux := "计数器不可用"
		if s.diskOK {
			diskFig, diskUnit = splitRate(diskSum * (1 << 20))
			aux = fmt.Sprintf("读 %s  写 %s", humanRate(s.diskRead), humanRate(s.diskWrite))
		}
		s.card(c, colDisk, "磁盘", fmt.Sprintf("%.0f MB/s", niceMax(diskSum)),
			diskFig, diskUnit, aux,
			s.histDisk, niceMax(diskSum), false)

		// 网络：PDH Network Interface(*) 求和，单位按量级自适应。
		netFig, netUnit := "—", ""
		netAux := "计数器不可用"
		netMB := 0.0
		if s.netOK {
			netMB = s.net / (1 << 20)
			netFig, netUnit = splitRate(s.net)
			netAux = humanRate(s.net) + "/s"
		}
		s.card(c, colNet, "网络", fmt.Sprintf("%.0f MB/s", niceMax(netMB)),
			netFig, netUnit, netAux,
			s.histNet, niceMax(netMB), !s.netOK)
	})
}

// card 画一张概况卡。hist 为空时只画一条基线；dim 为 true 表示该项暂不可用。
func (s *app) card(c *ui.Context, col ui.Color, title, upper, figure, unit, aux string,
	hist []float64, max float64, dim bool) {

	fg := colInk
	if dim {
		fg = colInk3
	}

	ui.Column(c).Grow(1).MinWidth(180).Padding(12).Gap(6).Radius(8).
		Background(colLayer).Border(1, colStroke).Children(func() {

		// 名称行
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(col.Alpha(0.9))
			ui.Text(c, title).FontSize(fsBody).TextColor(fg).SingleLine()
			ui.Spacer(c)
			ui.Text(c, upper).FontSize(fsSmall).TextColor(colInk3).SingleLine()
		})

		// 主读数：大数字 + 单位，基线对齐。
		ui.Row(c).AlignItems(ui.Baseline).Gap(4).Children(func() {
			ui.Text(c, figure).FontSize(fsFigure).FontWeight(300).TextColor(fg).SingleLine()
			if unit != "" {
				ui.Text(c, unit).FontSize(fsUnit).TextColor(colInk2).SingleLine()
			}
		})

		// 辅助行 + 曲线
		ui.Row(c).Grow(1).AlignItems(ui.End).Gap(8).Children(func() {
			ui.Text(c, aux).FontSize(fsSmall).TextColor(colInk3).SingleLine()
			ui.Box(c).Grow(1).Height(44).Draw(spark(hist, max, col))
		})
	})
}

// spark 返回曲线的绘制函数：折线 + 向下渐隐的填充。
func spark(hist []float64, max float64, col ui.Color) func(p *ui.Painter, r ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		if max <= 0 {
			max = 1
		}
		n := len(hist)
		if n < 2 {
			// 只有一点：画一条基线，避免卡片空着。
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, col.Alpha(0.25), 0)
			return
		}
		pts := make([][2]float32, n)
		for i, v := range hist {
			x := r.X + r.W*float32(i)/float32(n-1)
			ratio := v / max
			if ratio < 0 {
				ratio = 0
			}
			if ratio > 1 {
				ratio = 1
			}
			pts[i] = [2]float32{x, r.Y + r.H*(1-float32(ratio))}
		}
		// 填充：只在点数够多时铺，否则一两个点的填充会变成一大块色。
		if n >= 8 {
			for i := 0; i < n-1; i++ {
				x0, y0 := pts[i][0], pts[i][1]
				p.Fill(ui.Rect{X: x0, Y: y0, W: max32(1, pts[i+1][0]-x0), H: r.Y + r.H - y0},
					col.Alpha(0.13), 0)
			}
		}
		p.StrokePolyline(pts, 1.5, col)
	}
}

// splitRate 把字节/秒拆成「数字」与「单位」，供大字号与单位分别排版。
func splitRate(v float64) (string, string) {
	switch {
	case v >= 1<<20:
		return fmt.Sprintf("%.1f", v/(1<<20)), "MB/s"
	case v >= 1<<10:
		return fmt.Sprintf("%.0f", v/(1<<10)), "KB/s"
	default:
		return fmt.Sprintf("%.0f", v), "B/s"
	}
}

// humanRate 给辅助行用的单行速率文案。
func humanRate(v float64) string {
	num, unit := splitRate(v)
	return num + " " + unit
}

// niceMax 把量程取到 1/2/5 × 10^n，保证量程文字是整数且曲线不会天天变比例。
func niceMax(v float64) float64 {
	if v <= 1 {
		return 1
	}
	exp := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 5, 10} {
		if v <= m*exp {
			return m * exp
		}
	}
	return 10 * exp
}

// max32 是 float32 的较大值，填充条宽度至少 1px 才不会出现缝。
func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
