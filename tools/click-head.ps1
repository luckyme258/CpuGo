# 点表头验排序：先点一下列表空白处激活窗口，再点目标列头，截图。
param(
    [int]$Wait = 7,
    [int]$X = 745,     # 列头中心，默认「内存」
    [int]$Y = 237,
    [string]$Out = "E:\codes\CpuGo\_shot_sort.png"
)

Add-Type -AssemblyName System.Drawing
Add-Type @'
using System;
using System.Runtime.InteropServices;
public class W2 {
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint f);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref POINT p);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, IntPtr e);
    [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
    [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
    public struct RECT { public int Left, Top, Right, Bottom; }
    public struct POINT { public int X, Y; }
}
'@

[W2]::SetProcessDPIAware() | Out-Null

function Shot($hwnd, $path) {
    Start-Sleep -Milliseconds 1200
    $r = New-Object W2+RECT
    [W2]::GetWindowRect($hwnd, [ref]$r) | Out-Null
    $w = $r.Right - $r.Left; $h = $r.Bottom - $r.Top
    $bmp = New-Object System.Drawing.Bitmap $w, $h
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    # 点过之后第一帧常常是空的（窗口刚重绘），先抓一张丢掉再抓。
    $hdc = $g.GetHdc(); [W2]::PrintWindow($hwnd, $hdc, 2) | Out-Null; $g.ReleaseHdc($hdc)
    Start-Sleep -Milliseconds 400
    $hdc = $g.GetHdc(); [W2]::PrintWindow($hwnd, $hdc, 2) | Out-Null; $g.ReleaseHdc($hdc)
    $g.Dispose()
    $bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    "shot -> $path ($w x $h)"
}

function ClickAt($hwnd, $cx, $cy) {
    $pt = New-Object W2+POINT
    $pt.X = $cx; $pt.Y = $cy
    [W2]::ClientToScreen($hwnd, [ref]$pt) | Out-Null
    [W2]::SetCursorPos($pt.X, $pt.Y) | Out-Null
    Start-Sleep -Milliseconds 150
    [W2]::mouse_event(0x0002, 0, 0, 0, [IntPtr]0)
    Start-Sleep -Milliseconds 60
    [W2]::mouse_event(0x0004, 0, 0, 0, [IntPtr]0)
    Start-Sleep -Milliseconds 350
}

$p = Start-Process -FilePath "E:\codes\CpuGo\cpugo.exe" -PassThru
Start-Sleep -Seconds $Wait
$p.Refresh()
$hwnd = $p.MainWindowHandle
if ($hwnd -eq 0) { "no window"; Stop-Process -Id $p.Id -Force; exit 1 }

[W2]::ShowWindow($hwnd, 5) | Out-Null      # SW_SHOW：确保不是最小化
[W2]::SetForegroundWindow($hwnd) | Out-Null
Start-Sleep -Milliseconds 600

# 第一次点击常常只是把焦点抢过来，所以先点列表空白处，再点真正的目标
ClickAt $hwnd 500 640
ClickAt $hwnd $X $Y
Start-Sleep -Milliseconds 500

Shot $hwnd $Out
Stop-Process -Id $p.Id -Force
"done"