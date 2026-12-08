# 交互冒烟测试：启动 cpugo.exe，点一下「结束进程」，把确认框截下来。
# 只截图不确认——确认按钮会真的杀进程，测试时不能点。
param(
    [int]$Wait = 6,
    [string]$Out = "E:\codes\CpuGo\_shot_confirm.png"
)

Add-Type -AssemblyName System.Drawing

Add-Type @'
using System;
using System.Runtime.InteropServices;
public class W {
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint f);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
    [DllImport("user32.dll")] public static extern void mouse_event(uint f, uint dx, uint dy, uint d, IntPtr e);
    [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
    [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref POINT p);
    public struct RECT { public int Left, Top, Right, Bottom; }
    public struct POINT { public int X, Y; }
}
'@

function Shot($hwnd, $path) {
    $r = New-Object W+RECT
    [W]::GetWindowRect($hwnd, [ref]$r) | Out-Null
    $w = $r.Right - $r.Left; $h = $r.Bottom - $r.Top
    $bmp = New-Object System.Drawing.Bitmap $w, $h
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $hdc = $g.GetHdc()
    [W]::PrintWindow($hwnd, $hdc, 2) | Out-Null
    $g.ReleaseHdc($hdc)
    $g.Dispose()
    $bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    "shot -> $path ($w x $h)"
}

$exe = "E:\codes\CpuGo\cpugo.exe"
$p = Start-Process -FilePath $exe -PassThru
Start-Sleep -Seconds $Wait

$p.Refresh()
$hwnd = $p.MainWindowHandle
if ($hwnd -eq 0) { "no window"; Stop-Process -Id $p.Id -Force; exit 1 }

[W]::SetForegroundWindow($hwnd) | Out-Null
Start-Sleep -Milliseconds 400

# 「结束进程」按钮在客户区约 (908..995, 57..86)，中心换算成屏幕坐标。
# PostMessage 发合成消息 mygo 不认，得用真光标：窗口已 SetForegroundWindow，
# 点完立刻把光标移开，不干扰后面的截图。
$pt = New-Object W+POINT
$pt.X = 951; $pt.Y = 71
[W]::ClientToScreen($hwnd, [ref]$pt) | Out-Null
[W]::SetCursorPos($pt.X, $pt.Y) | Out-Null
Start-Sleep -Milliseconds 200
[W]::mouse_event(0x0002, 0, 0, 0, [IntPtr]0)   # LEFTDOWN
Start-Sleep -Milliseconds 60
[W]::mouse_event(0x0004, 0, 0, 0, [IntPtr]0)   # LEFTUP
[W]::SetCursorPos($pt.X - 400, $pt.Y + 300) | Out-Null
Start-Sleep -Milliseconds 800

Shot $hwnd $Out

# 收尾：Esc 关掉对话框再杀进程，避免留下窗口
$esc = [IntPtr]((1 -shl 16) -bor 0x1B)
[W]::PostMessage($hwnd, 0x0100, [IntPtr]0x1B, [IntPtr]1) | Out-Null
Start-Sleep -Milliseconds 300
Stop-Process -Id $p.Id -Force
"done"