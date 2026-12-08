package main

import "github.com/egoist/mygo/ui"

// 设计令牌。数值与取舍见 docs/UI规格.md：
// 纯黑底、全部层级靠 1px 描边与白色低透明度叠加区分，字号只有 12/13/20/34 四档。
var (
	colBG      = ui.Hex("#000000")
	colLayer   = ui.RGBA(255, 255, 255, 0.06) // 卡片、概况带
	colLayerHi = ui.RGBA(255, 255, 255, 0.10) // 按钮底、chip
	colHover   = ui.RGBA(255, 255, 255, 0.08)
	colPress   = ui.RGBA(255, 255, 255, 0.05)
	colStroke  = ui.RGBA(255, 255, 255, 0.12)
	colStrokeH = ui.RGBA(255, 255, 255, 0.20)

	// 浮层底色必须不透明：黑底上半透明面板会把下面的表格透出来。
	colPanel        = ui.Hex("#161616")
	colStrokeStrong = ui.RGBA(255, 255, 255, 0.20)

	colInk  = ui.Hex("#ffffff")
	colInk2 = ui.Hex("#c3c7d1")
	colInk3 = ui.Hex("#8a8f9e")

	colAccent = ui.Hex("#4cc2ff")
	colSel    = ui.RGBA(76, 194, 255, 0.14)
	colDanger = ui.Hex("#ff6a5c")

	colCPU  = ui.Hex("#46cff4")
	colMem  = ui.Hex("#9b8cff")
	colDisk = ui.Hex("#f4b446")
	colNet  = ui.Hex("#4fd18b")

	colHeat = ui.RGB(244, 170, 60)
)

const (
	hTitle  = 48 // 标题栏
	hPage   = 40 // 页面栏
	hHead   = 36 // 表头每一行
	hRow    = 40 // 表格行高
	hStatus = 36 // 状态栏

	fsBody   = 13
	fsSmall  = 12
	fsFigure = 34 // 概况带主读数
	fsUnit   = 20 // 单位

	gap = 16
	pad = 8
)

// mono 是数字列的字体：等宽，刷新时数字不会左右抖。
const mono = "Consolas"

// appTheme 把令牌套进 mygo 主题，供内置控件（滚动条、按钮、分割条）使用。
func appTheme() *ui.Theme {
	t := *ui.DarkTheme()
	t.Background = colBG
	t.Surface = colLayer
	t.SurfaceHover = colHover
	t.SurfacePressed = colPress
	t.Border = colStroke
	t.Text = colInk
	t.TextMuted = colInk3
	t.Accent = colAccent
	t.AccentText = ui.Hex("#00213b")
	t.Danger = colDanger
	t.Selection = colSel
	t.Focus = colAccent
	t.FocusRingWidth = 2
	t.FocusRingOffset = 2
	t.Radius = 6
	t.Spacing = 4
	t.FontSize = fsBody
	t.ScrollbarWidth = 8
	return &t
}
