param(
  [string]$Exe = "E:\codes\CpuGo\cpugo.exe",
  [string]$Out = "E:\codes\CpuGo\_shot.png",
  [int]$Wait = 4,
  [string]$Env = ""
)

# 截 mygo 窗口必须用 PrintWindow(PW_RENDERFULLCONTENT)：
# mygo 是 GPU 合成，GDI 的 BitBlt 全屏截图抓不到画面，只会得到桌面。
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class Cap {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
  [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr hdc, uint flags);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
}
"@

[Cap]::SetProcessDPIAware() | Out-Null
# -Env "NAME=1;OTHER=2" 给被测进程加环境变量，用来开关调试态（例如直接打开确认框）
if ($Env) {
  foreach ($kv in $Env.Split(";")) {
    if (-not $kv) { continue }
    $i = $kv.IndexOf("=")
    [Environment]::SetEnvironmentVariable($kv.Substring(0, $i), $kv.Substring($i + 1), "Process")
  }
}
$proc = Start-Process -FilePath $Exe -PassThru
Start-Sleep -Seconds $Wait
$proc.Refresh()
$h = $proc.MainWindowHandle
if ($h -eq [IntPtr]::Zero) { Write-Output "no window handle"; exit 1 }

$r = New-Object Cap+RECT
[Cap]::GetWindowRect($h, [ref]$r) | Out-Null
$w = $r.R - $r.L
$hh = $r.B - $r.T
$bmp = New-Object System.Drawing.Bitmap($w, $hh)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$hdc = $g.GetHdc()
[Cap]::PrintWindow($h, $hdc, 2) | Out-Null
$g.ReleaseHdc($hdc)
$g.Dispose()
$bmp.Save($Out, [System.Drawing.Imaging.ImageFormat]::Png)
$bmp.Dispose()

$proc.Refresh()
Write-Output ("captured {0}x{1} -> {2}  proc={3}" -f $w, $hh, $Out, $proc.Id)
Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue