package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/luckyme258/CpuGo/internal/elevate"
)

// titleBar 是 48px 顶栏：标识 + 名称 + 搜索框，窗口按钮由系统画在右侧。
func (s *app) titleBar(c *ui.Context) {
	bar := c.TitleBar()
	w, _ := c.Size()

	// 搜索框宽 = 窗口 30%，夹在 220~480 之间。
	sw := w * 0.3
	if sw < 220 {
		sw = 220
	}
	if sw > 480 {
		sw = 480
	}
	if w < 560 {
		sw = w - 200
	}

	ui.Row(c).Height(hTitle).Padding(0, bar.Right+gap, 0, gap).
		AlignItems(ui.Center).Gap(pad).DragWindow().Children(func() {

		ui.Box(c).Size(26, 26).Radius(8).Background(colLayerHi)
		ui.Text(c, "CpuGo").FontSize(15).FontWeight(600).TextColor(colInk)

		ui.Spacer(c)

		if sw > 120 {
			field := ui.SearchField(c, &s.query)
			field.Width(sw)
			field.Placeholder("搜索进程")
			field.Label("搜索进程")
			if field.Changed() {
				s.refilter()
				s.sel = -1
			}
		}

		ui.Spacer(c)
	})
}

// pageBar 是 40px 页面栏：左标签（带 16×3 指示条），右侧页面控件。
func (s *app) pageBar(c *ui.Context) {
	ui.Row(c).Height(hPage).Padding(0, gap, 0, gap).AlignItems(ui.Center).
		Children(func() {

			// 选中标签：文字 + 下方 16×3 强调色指示条。
			ui.Column(c).Height(hPage).Justify(ui.Center).AlignItems(ui.Center).Gap(4).
				Children(func() {
					ui.Text(c, "进程").FontSize(fsBody).FontWeight(500).TextColor(colInk)
					ui.Box(c).Size(16, 3).Radius(2).Background(colAccent)
				})

			ui.Spacer(c)

			if s.status != "" {
				ui.Text(c, s.status).FontSize(fsSmall).TextColor(colInk3).SingleLine().MaxWidth(520)
			}

			if !isAdmin() {
				relaunch := ui.Button(c, "以管理员身份重启").Height(30).FontSize(fsBody)
				// 上一次结束进程撞了权限墙时把按钮点亮，让"下一步该点哪"
				// 不需要读状态栏也能看出来。
				if s.needElevate {
					relaunch.Background(ui.RGBA(76, 194, 255, 0.18)).
						BorderColor(colAccent).TextColor(colInk)
				}
				if relaunch.Clicked() {
					if err := elevate.Relaunch(); err != nil {
						s.status = "提权失败：" + err.Error()
					}
				}
			}

			kill := ui.Button(c, "结束进程").Height(30).FontSize(fsBody)
			kill.Background(ui.RGBA(255, 106, 92, 0.14)).
				BorderColor(ui.RGBA(255, 106, 92, 0.55)).
				TextColor(colDanger)
			if s.sel < 0 {
				kill.Disabled(true)
			} else if kill.Clicked() {
				s.killSelected()
			}
		})
}

// statusBar 是 36px 底栏：左侧统计，右侧刷新节拍与权限。
func (s *app) statusBar(c *ui.Context) {
	threads, handles := s.totals()

	ui.Row(c).Height(hStatus).Padding(0, gap, 0, gap).AlignItems(ui.Center).Gap(gap).
		Children(func() {

			ui.Text(c, "v0.1.0").FontSize(fsSmall).TextColor(colInk3)
			ui.Textf(c, "线程 %s", thousands(int(threads))).FontSize(fsSmall).TextColor(colInk3)
			ui.Textf(c, "句柄 %s", thousands(int(handles))).FontSize(fsSmall).TextColor(colInk3)
			if s.diskOK {
				ui.Textf(c, "磁盘 读 %s 写 %s", humanRate(s.diskRead), humanRate(s.diskWrite)).
					FontSize(fsSmall).TextColor(colInk3)
			}

			ui.Spacer(c)

			ui.Box(c).Size(6, 6).Radius(3).Background(colAccent)
			ui.Textf(c, "每 %d 秒刷新", int(refreshInterval.Seconds())).
				FontSize(fsSmall).TextColor(colInk3)
			if !s.updated.IsZero() {
				ui.Textf(c, "上次 %s", s.updated.Format("15:04:05")).FontSize(fsSmall).TextColor(colInk3)
			}
			chip := ui.Text(c, adminLabel()).FontSize(fsSmall).TextColor(colInk3).
				PaddingX(6).PaddingY(2).Radius(4).Background(colLayerHi)
			if s.needElevate && !isAdmin() {
				chip.TextColor(colDanger).Background(ui.RGBA(255, 106, 92, 0.14))
			}
		})
}

func adminLabel() string {
	if isAdmin() {
		return "管理员"
	}
	return "标准权限"
}

// thousands 给整数加千位分隔：101267 → 101,267。
func thousands(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}
