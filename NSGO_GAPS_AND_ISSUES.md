# NSGo v0.8.0 迁移能力摸底与已提交 Issue 记录

> 基线版本：`github.com/nsgo-dev/nsgo v0.8.0`
> 迁移进度：已完成全部 11 个页面与数据层（Grafana/TeslaMate SQL、交互式 Canvas 曲线、TeslaCam 目录扫描、MP4 SEI 遥测解析、四路行车记录仪同步播放器）

---

## 一、已提交到 `nsgo-dev/nsgo` 的 Issue 与评论

| 编号 | 类型 | 标题 | 链接 | 当前规避措施 |
| --- | --- | --- | --- | --- |
| `#7211` | Bug | Android `VideoNode` 设置不支持的 `Rate` 时未捕获 `setPlaybackParams` 异常导致崩溃 | https://github.com/nsgo-dev/nsgo/issues/7211 | [dashcam_player.go](dashcam_player.go) 在 Android 端将原生倍速上限限制为 `2x`，更高倍速回退定时跳帧 |
| `#7212` | Enhancement | `core.Scope.SaveFile` 缺少从 `io.Reader` / Android SAF `content://` URI 零拷贝流式导出的能力 | https://github.com/nsgo-dev/nsgo/issues/7212 | [view_dashcam.go](view_dashcam.go) 在 `dir.Path == ""` 时先暂存到临时文件再调用 `SaveFile` 并清理 |
| `#7213` | Enhancement | 移动端缺少保存视频到系统相册的 `SaveVideo` API（iOS Photos / Android `MediaStore.Video`） | https://github.com/nsgo-dev/nsgo/issues/7213 | 当前先通过 `SaveFile` 导出到用户选择目录 |
| `#7214` | Enhancement | 缺少跨平台外接 U 盘 / 可移动存储卷接入检测与挂载通知 API | https://github.com/nsgo-dev/nsgo/issues/7214 | [view_usb_connect.go](view_usb_connect.go) 提供手动选择目录 + 持久化目录令牌自动重开 |
| `#27`（补充评论） | Follow-up | 补充四路行车记录仪同步 + `16x/32x` 跳帧场景，支持重开 `core.Video.OnSeek` | https://github.com/nsgo-dev/nsgo/issues/27#issuecomment-8171256085 | 当前通过 `OnProgress` 漂移阈值（>220ms）+ 200ms 跳帧定时器近似同步 |

---

## 二、NSGo v0.8.0 已原生支持的关键能力

- **目录持久化授权**：`cx.PickDirectories(PickDirectoriesOptions{Persist: true})` / `OpenDirectory` / `ReleaseDirectory`（macOS/iOS Security-Scoped Bookmark + Android SAF 持久授权）。
- **Android SAF 随机读**：`Directory.Open(name)` 实现 `io.ReadSeekCloser` + `io.ReaderAt`，供 Go MP4 SEI 解析器直接跳读 `moov` 和 SEI NAL。
- **零拷贝视频播放**：`Directory.MediaURI(name)` + `core.Video`（Apple `AVPlayer` + Android `MediaPlayer`/`TextureView`），无需引入 `nsgo-media`（FFmpeg）即可硬件解码特斯拉 MP4。
- **多点触控缩放/平移**：`core.View{PanValues, PinchValue, Animated}` + `core.Canvas` 交互式曲线与 G 值矢量仪。
