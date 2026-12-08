// Package icons 从可执行文件里取出应用图标，交给界面显示。
//
// 走 shell32!SHGetFileInfo 拿 HICON，再 DrawIconEx 到一个 32bpp 的
// DIB 上读出像素。比起自己解析 PE 资源，这条路对 lnk、无图标 exe、
// UWP 宿主进程的处理与资源管理器完全一致。
package icons

import (
	"errors"
	"image"
	"syscall"
	"unsafe"
)

const (
	shgfiIcon              = 0x00000100
	shgfiLargeIcon         = 0x00000000
	shgfiUseFileAttributes = 0x00000010
	fileAttributeNormal    = 0x00000080

	dibRGBColors = 0
	biRGB        = 0
	diNormal     = 0x0003
	iconSize     = 32
)

type shFileInfo struct {
	hIcon         uintptr
	iIcon         int32
	dwAttributes  uint32
	szDisplayName [260]uint16
	szTypeName    [80]uint16
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")
	gdi32   = syscall.NewLazyDLL("gdi32.dll")

	procSHGetFileInfoW     = shell32.NewProc("SHGetFileInfoW")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
	procDrawIconEx         = user32.NewProc("DrawIconEx")
	procGetDC              = user32.NewProc("GetDC")
	procReleaseDC          = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
)

// Extract 返回路径对应 exe 的 32×32 图标（ARGB），失败时返回错误。
// 调用方应当自己缓存，这个函数每次都重新问一次系统。
func Extract(path string) (image.Image, error) {
	src, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var fi shFileInfo
	r, _, _ := procSHGetFileInfoW.Call(
		uintptr(unsafe.Pointer(src)),
		fileAttributeNormal,
		uintptr(unsafe.Pointer(&fi)),
		unsafe.Sizeof(fi),
		shgfiIcon|shgfiLargeIcon|shgfiUseFileAttributes,
	)
	if r == 0 || fi.hIcon == 0 {
		return nil, errors.New("SHGetFileInfo 没拿到图标")
	}
	defer procDestroyIcon.Call(fi.hIcon)

	img, err := drawIcon(fi.hIcon)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// drawIcon 把 HICON 画到一块 32 位自上而下的 DIB 上读像素，
// 这样 alpha 通道会被系统按图标本身的透明信息填好。
func drawIcon(hIcon uintptr) (image.Image, error) {
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC 失败")
	}
	defer procReleaseDC.Call(0, screen)

	memDC, _, _ := procCreateCompatibleDC.Call(screen)
	if memDC == 0 {
		return nil, errors.New("CreateCompatibleDC 失败")
	}
	defer procDeleteDC.Call(memDC)

	bi := bitmapInfo{Header: bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:       iconSize,
		Height:      -iconSize, // 负数 = 自上而下
		Planes:      1,
		BitCount:    32,
		Compression: biRGB,
	}}
	var bits unsafe.Pointer
	hbm, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)),
		dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return nil, errors.New("CreateDIBSection 失败")
	}
	defer procDeleteObject.Call(hbm)

	old, _, _ := procSelectObject.Call(memDC, hbm)
	if old != 0 {
		defer procSelectObject.Call(memDC, old)
	}

	ok, _, _ := procDrawIconEx.Call(memDC, 0, 0, hIcon, iconSize, iconSize, 0, 0, diNormal)
	if ok == 0 {
		return nil, errors.New("DrawIconEx 失败")
	}

	px := unsafe.Slice((*byte)(bits), iconSize*iconSize*4)
	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))
	anyAlpha := false
	for i := 0; i < iconSize*iconSize; i++ {
		b, g, r, a := px[i*4], px[i*4+1], px[i*4+2], px[i*4+3]
		if a != 0 {
			anyAlpha = true
		}
		img.Pix[i*4] = r
		img.Pix[i*4+1] = g
		img.Pix[i*4+2] = b
		img.Pix[i*4+3] = a
	}
	// 少数老图标不带 alpha，DIB 里 alpha 全是 0：当成不透明，
	// 否则整块图标会被画成透明看不见。
	if !anyAlpha {
		for i := 0; i < iconSize*iconSize; i++ {
			img.Pix[i*4+3] = 255
		}
	}
	return img, nil
}
