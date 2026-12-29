# Temate

Temate 是一款基于 **NSGo**（纯 Go 跨平台原生 UI 框架）构建的 **TeslaMate 车辆数据 & Tesla 行车记录仪** 客户端，支持 macOS、iOS、Android 等多端运行。

> 原 Tauri + Vue 3 版本已完整归档至 [`tauri`](../../tree/tauri) 分支。

## 主要功能

- **车辆首页**：实时停放/状态计时、车内外温度、实车车型/车漆/轮毂展示、电量与续航、近 24 小时车辆状态时间轴、胎压监控、半年月度里程。
- **行程与统计**：月度行程报告与驾驶/充电日历、行程记录分页列表、行程详情统计与交互式速度/功率/电量曲线。
- **充电与停车**：充电记录、充电详情与交互式充电功率/电量/续航曲线、停车记录与休眠率统计、胎压历史趋势。
- **行车记录仪（TeslaCam）**：外接 U 盘 / 文件夹持久化授权、Recent / Saved / Sentry 录像扫描、四路视角同步播放、MP4 SEI 遥测数据解析与导出。

## 开发与验证

需要安装 Go 1.27+ 与 [NSGo CLI](https://github.com/nsgo-dev/nsgo)。

```bash
# 本地启动开发预览
nsgo dev .

# 运行单元测试
go test -v ./...

# 多端编译校验
nsgo check -target macos_arm64,ios_simulator,android_arm64 .
```

## 相关文档

- [NSGO_GAPS_AND_ISSUES.md](NSGO_GAPS_AND_ISSUES.md)：NSGo v0.8.0 能力摸底与已提交上游 Issue 跟踪。
