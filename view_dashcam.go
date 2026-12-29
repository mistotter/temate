package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/dashcam"
)

func DashcamView(cx *core.Scope, app *AppState) core.Node {
	category := core.NewSignal(cx, dashcam.Categories[0].Directory)
	clips := core.NewSignalFunc(cx, []dashcam.Clip(nil), nil)
	selectedClip := core.NewSignal[*dashcam.Clip](cx, nil)

	scanning := core.NewSignal(cx, false)
	scanInfo := core.NewSignal(cx, "")
	errText := core.NewSignal(cx, "")
	exportStatus := core.NewSignal(cx, "")

	playbackSec := core.NewSignal(cx, 0.0)
	playbackSeekGen := core.NewSignal(cx, uint64(0))

	var scanCancel atomic.Pointer[context.CancelFunc]
	cancelScan := func() {
		if prev := scanCancel.Swap(nil); prev != nil {
			(*prev)()
		}
	}
	cx.Cleanup(cancelScan)

	startScan := func(dir *core.Directory, cat string) {
		cancelScan()
		if dir == nil {
			clips.Set(nil)
			selectedClip.Set(nil)
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		scanCancel.Store(&cancel)
		scanning.Set(true)
		errText.Set("")
		scanInfo.Set("正在扫描录像目录…")

		d := *dir
		go func() {
			targetDir := "."
			if found, ok, err := dashcam.FindCategoryDir(d, ".", cat); err == nil && ok {
				targetDir = found
			}
			foundClips, err := dashcam.ScanClips(ctx, d, targetDir, d.Name, func(dirs, count int) {
				cx.Post(func() {
					if ctx.Err() == nil {
						scanInfo.Set(fmt.Sprintf("已扫描 %d 个目录，发现 %d 个片段…", dirs, count))
					}
				})
			})
			cx.Post(func() {
				if ctx.Err() != nil {
					return
				}
				scanning.Set(false)
				if err != nil {
					errText.Set(err.Error())
					clips.Set(nil)
					selectedClip.Set(nil)
					return
				}
				clips.Set(foundClips)
				scanInfo.Set(fmt.Sprintf("共 %d 个片段（%s）", len(foundClips), targetDir))
				if len(foundClips) > 0 {
					first := foundClips[0]
					selectedClip.Set(&first)
				} else {
					selectedClip.Set(nil)
				}
			})
		}()
	}

	cx.Effect(func() {
		dir := app.PickedDir.Get()
		cat := category.Get()
		startScan(dir, cat)
	})

	pickFolder := func() {
		errText.Set("")
		cx.PickDirectories(core.PickDirectoriesOptions{
			Title:   "选择 TeslaCam 文件夹",
			Button:  "选择文件夹",
			Persist: true,
		}, func(dirs []core.Directory, err error) {
			if err != nil {
				errText.Set("选择文件夹失败：" + err.Error())
				return
			}
			if len(dirs) == 0 {
				return
			}
			dir := dirs[0]
			if dir.Token != "" {
				_ = app.Storage.SetItem(storageDirTokenKey, dir.Token)
			}
			cp := dir
			app.PickedDir.Set(&cp)
		})
	}

	exportPrimary := func() {
		dir := app.PickedDir.GetUntracked()
		clip := selectedClip.GetUntracked()
		if dir == nil || clip == nil {
			return
		}
		primary := clip.PrimaryVideo()
		if primary == nil {
			return
		}
		exportStatus.Set("正在准备导出原片…")
		d := *dir
		rel := primary.Entry.Path
		name := primary.Entry.Name

		if d.Path != "" {
			srcPath := filepath.Join(d.Path, filepath.FromSlash(rel))
			cx.SaveFile(core.SaveOptions{
				Name:  name,
				MIME:  "video/mp4",
				Path:  srcPath,
				Title: "导出行车记录仪原片",
			}, func(saved bool, dst string, err error) {
				if err != nil {
					exportStatus.Set("导出失败：" + err.Error())
				} else if !saved {
					exportStatus.Set("已取消导出")
				} else {
					exportStatus.Set("导出成功：" + dst)
				}
			})
			return
		}

		// Workaround for NSGo #7212: stage pathless Android SAF source into a temporary file.
		go func() {
			src, err := d.Open(rel)
			if err != nil {
				cx.Post(func() { exportStatus.Set("读取源录像失败：" + err.Error()) })
				return
			}
			tmp, err := os.CreateTemp("", "temate-export-*.mp4")
			if err != nil {
				_ = src.Close()
				cx.Post(func() { exportStatus.Set("创建临时文件失败：" + err.Error()) })
				return
			}
			tmpPath := tmp.Name()
			_, copyErr := io.Copy(tmp, src)
			_ = src.Close()
			closeErr := tmp.Close()
			if copyErr != nil || closeErr != nil {
				_ = os.Remove(tmpPath)
				if copyErr == nil {
					copyErr = closeErr
				}
				cx.Post(func() { exportStatus.Set("暂存原片失败：" + copyErr.Error()) })
				return
			}
			cx.Post(func() {
				cx.SaveFile(core.SaveOptions{
					Name:  name,
					MIME:  "video/mp4",
					Path:  tmpPath,
					Title: "导出行车记录仪原片",
				}, func(saved bool, _ string, err error) {
					_ = os.Remove(tmpPath)
					if err != nil {
						exportStatus.Set("导出失败：" + err.Error())
					} else if !saved {
						exportStatus.Set("已取消导出")
					} else {
						exportStatus.Set("导出成功")
					}
				})
			})
		}()
	}

	catOptions := make([]ui.Option[string], len(dashcam.Categories))
	for i, c := range dashcam.Categories {
		catOptions[i] = ui.Option[string]{Value: c.Directory, Label: c.Name}
	}

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgHome,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("Temate", "行车记录仪", app.Back, ui.Button{
				TestID:  "pick-folder",
				Text:    "换目录",
				Variant: ui.ButtonSecondary,
				OnPress: pickFolder,
			}),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 12},
				core.Text{
					TestID: "folder-status",
					ContentFunc: func() string {
						if d := app.PickedDir.Get(); d != nil {
							return "当前目录：" + d.Name
						}
						return "未选择 TeslaCam 目录"
					},
					Style: core.Style{FontSize: 12, Color: colMuted2},
				},
				core.Show{
					When: func() bool { return errText.Get() != "" },
					Then: func(*core.Scope) core.Node {
						return core.Text{ContentFunc: errText.Get, Style: core.Style{FontSize: 12, Color: colRed}}
					},
				},
				DashcamPlayer(cx, dashcamPlayerProps{
					Dir:  app.PickedDir.Get,
					Clip: selectedClip.Get,
					OnTime: func(sec float64, _ bool, gen uint64) {
						playbackSec.Set(sec)
						playbackSeekGen.Set(gen)
					},
				}),
				DashcamTelemetryCard(cx, dashcamTelemetryProps{
					Dir:     app.PickedDir.Get,
					Clip:    selectedClip.Get,
					TimeSec: playbackSec.Get,
					SeekGen: playbackSeekGen.Get,
				}),
				core.Show{
					When: func() bool { return selectedClip.Get() != nil },
					Then: func(*core.Scope) core.Node {
						return core.HStack(
							core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
							ui.Button{TestID: "export-video", Text: "导出前摄原片", Variant: ui.ButtonSecondary, OnPress: exportPrimary},
							core.Text{ContentFunc: exportStatus.Get, Style: core.Style{FontSize: 12, Color: colMuted2, FlexGrow: 1}},
						)
					},
				},
				ui.Tabs[string]{
					Equal:    true,
					Options:  catOptions,
					Value:    category.Get,
					OnChange: category.Set,
				},
				core.Text{ContentFunc: scanInfo.Get, Style: core.Style{FontSize: 12, Color: colMuted2}},
				core.Dynamic(func(*core.Scope) core.Node {
					list := clips.Get()
					if scanning.Get() && len(list) == 0 {
						return dashcamListSkeletons()
					}
					if len(list) == 0 {
						return emptyCard("请选择包含 RecentClips / SavedClips / SentryClips 的 TeslaCam 文件夹。")
					}
					cur := selectedClip.Get()
					rows := make([]core.Node, 0, min(len(list), 50))
					for i := 0; i < len(list) && i < 50; i++ {
						c := list[i]
						isSel := cur != nil && cur.ID == c.ID
						bg := colCard
						border := colBorder
						if isSel {
							bg = colBlueSoft
							border = colBlue
						}
						primary := c.PrimaryVideo()
						sizeLabel := ""
						if primary != nil {
							sizeLabel = dashcam.FormatSize(primary.Entry.Size)
						}
						rows = append(rows, core.View{
							Role:  core.RoleButton,
							Label: c.Date + " " + c.Time,
							OnPress: func(core.PressEvent) {
								cp := c
								selectedClip.Set(&cp)
							},
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifySpaceBetween,
								Padding:        core.Symmetric(10, 12),
								CornerRadius:   10,
								Background:     bg,
								BorderWidth:    1,
								BorderColor:    border,
							},
							Children: []core.Node{
								core.VStack(
									core.Style{Gap: 2},
									core.Text{Content: c.Date + " " + c.Time, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, Color: colTextDark}},
									core.Text{Content: fmt.Sprintf("%s · %d 路视角", c.Folder, len(c.Videos)), Style: core.Style{FontSize: 11, Color: colMuted2}},
								),
								core.Text{Content: sizeLabel, Style: core.Style{FontSize: 12, Color: colMuted2}},
							},
						})
					}
					return core.VStack(core.Style{Gap: 6}, rows...)
				}),
			),
		},
	}
}
