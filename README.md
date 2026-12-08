# CpuGo

把 [Argus](https://github.com/Ray-lea/Argus)（Rust + GPUI 的 Windows 任务管理器）改造成 **Go + [egoist/mygo](https://github.com/egoist/mygo) 原生控件** 的本地实现。

- 参考实现：`Ray-lea/Argus`，AGPL-3.0，克隆在 `reference/Argus`（该目录被 `.gitignore` 排除，不随本仓分发）
- 同类同栈先例：`PIiZig`（B 站客户端，Go + mygo + 外置 mpv），作为工程组织与 mygo 用法的参照
- 目标平台：Windows 10 1809+ / Windows 11，x64（ARM64 后续再看）

## 许可证注意

Argus 为 **AGPL-3.0**。本仓代码由参考实现翻译/改写而来时属于衍生作品，**发布时必须同样以 AGPL-3.0 开源**，并保留原项目署名与变更说明。纯自研部分不受此约束，但分发时仍按整包 AGPL 处理。

## 当前状态

- [x] 参考仓库克隆（`reference/Argus` @ `54a2d78d`）
- [ ] 架构拆解（Rust crate → Go 包映射）
- [ ] 骨架与首个可运行窗口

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