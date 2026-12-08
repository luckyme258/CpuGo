# CpuGo

把 [Argus](https://github.com/Ray-lea/Argus)（Rust + GPUI 的 Windows 任务管理器）改造成 **Go + [egoist/mygo](https://github.com/egoist/mygo) 原生控件** 的本地实现。

- 参考实现：`Ray-lea/Argus`，AGPL-3.0，克隆在 `reference/Argus`（该目录被 `.gitignore` 排除，不随本仓分发）
- 同类同栈先例：`PIiZig`（B 站客户端，Go + mygo + 外置 mpv），作为工程组织与 mygo 用法的参照
- 目标平台：Windows 10 1809+ / Windows 11，x64（ARM64 后续再看）

## 许可证注意

Argus 为 **AGPL-3.0**。本仓代码由参考实现翻译/改写而来时属于衍生作品，**发布时必须同样以 AGPL-3.0 开源**，并保留原项目署名与变更说明。纯自研部分不受此约束，但分发时仍按整包 AGPL 处理。

## 当前状态

- [x] 参考仓库克隆（`reference/Argus` @ `54a2d78d`）
- [x] 采集层：进程快照（CPU 时间 / 内存）+ 结束进程
- [x] 整机磁盘读写（PDH `PhysicalDisk(_Total)`）与网络吞吐（PDH `Network Interface(*)` 求和）
- [x] 界面：纯黑高对比主题、概况带四卡曲线、固定栅格表格、应用图标
- [x] 结束进程：二次确认 + 关键系统进程保护名单 + 权限失败的提权引导
- [x] 表头点击排序（保留排序意图，默认 CPU 降序）
- [x] 图标缓存按 10 分钟不活跃回收，PID 复用按创建时间识别
- [ ] 详情面板 / 进程树
- [ ] 架构拆解（Rust crate → Go 包映射）

![界面](preview.png)

范围刻意收窄：**看进程、看整机 CPU/内存/磁盘/网络、结束进程**。不做提权服务、
不做服务页/启动项/连接页/历史/句柄——需要管理员权限时用「以管理员身份重启」自己拉自己一次。

## 数据口径

- 进程列表来自 `ntdll!NtQuerySystemInformation(SystemProcessInformation)`，
  与任务管理器同源，标准用户权限即可获得全系统视图；一次全量快照约 5ms / 150 进程
- CPU 占用用差值法：所有进程（含 PID 0 的空闲时间）的 CPU 时间增量之和 = 间隔 × 核心数，
  进程占比 = 自身增量 ÷ 总和。5 秒刷新即 5 秒区间平均值
- 内存列是工作集（含共享页），私有列是提交量（含被换出的页），所以私有偶尔大于工作集
- 图标走 `shell32!SHGetFileInfo` 拿 HICON，再 `DrawIconEx` 到 32bpp DIB 读像素；
  进程路径由 `QueryFullProcessImageName` 提供，每个 PID 只问一次并缓存
- 保护名单只拦真正致命的（csrss / winlogon / lsass / services / smss / wininit、
  System、Registry、Memory Compression）。svchost、explorer 这类不拦，与任务管理器一致

## 计划目录

```
cmd/cpugo/           入口
internal/collect/    采集层（NT / Win32 / PDH）
internal/viewlogic/  视图状态、排序、分页、历史（对应 argus-view-logic）
internal/ui/         mygo 界面层
internal/ipc/        （待定）提权服务通信
reference/           参考实现，不入库
```

## 构建

```powershell
go build -ldflags "-s -w -H=windowsgui" -o cpugo.exe ./cmd/cpugo
```