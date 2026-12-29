package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

type stateInfo struct {
	Key   string
	Label string
	Desc  string
	Color core.Color
}

var historyStateDefs = []stateInfo{
	{Key: "driving", Label: "行驶中", Desc: "车辆正在行驶，当前行程尚未结束。", Color: core.RGB(0x079bf2)},
	{Key: "charging", Label: "充电中", Desc: "车辆已连接充电设备并正在充电。", Color: core.RGB(0xff902e)},
	{Key: "online", Label: "在线", Desc: "车辆已唤醒，并与服务器保持连接。", Color: core.RGB(0x2bcd50)},
	{Key: "asleep", Label: "休眠", Desc: "车辆未处于活动状态，通常为低功耗休眠或暂时未连接。", Color: core.RGB(0x6977ff)},
	{Key: "updating", Label: "更新中", Desc: "车辆正在安装软件更新。", Color: core.RGB(0xd52be5)},
	{Key: "unknown", Label: "未知", Desc: "暂未取得状态数据，或返回了未识别的状态。", Color: core.RGB(0x777b82)},
}

func lookupStateInfo(key string) stateInfo {
	for _, s := range historyStateDefs {
		if s.Key == key {
			return s
		}
	}
	return historyStateDefs[len(historyStateDefs)-1]
}

type resolvedSegment struct {
	State   string
	StartMs int64
	EndMs   int64
	Width   float64
}

func buildHistorySegments(h teslamate.CarStateHistory) []resolvedSegment {
	if len(h.Intervals) == 0 || h.WindowEndMs <= h.WindowStartMs {
		return nil
	}
	var segs []resolvedSegment
	appendSeg := func(st string, startMs, endMs int64) {
		if n := len(segs); n > 0 && segs[n-1].State == st && segs[n-1].EndMs == startMs {
			segs[n-1].EndMs = endMs
			return
		}
		segs = append(segs, resolvedSegment{State: st, StartMs: startMs, EndMs: endMs})
	}
	cursor := h.WindowStartMs
	for _, iv := range h.Intervals {
		s := max(iv.StartMs, h.WindowStartMs, cursor)
		e := min(iv.EndMs, h.WindowEndMs)
		if e <= s {
			continue
		}
		if s > cursor {
			appendSeg("unknown", cursor, s)
		}
		raw := strings.ToLower(iv.State)
		st := "unknown"
		if raw == "offline" {
			st = "asleep"
		} else {
			for _, d := range historyStateDefs {
				if d.Key == raw {
					st = raw
					break
				}
			}
		}
		appendSeg(st, s, e)
		cursor = e
	}
	if cursor < h.WindowEndMs {
		appendSeg("unknown", cursor, h.WindowEndMs)
	}
	span := float64(h.WindowEndMs - h.WindowStartMs)
	for i := range segs {
		segs[i].Width = float64(segs[i].EndMs-segs[i].StartMs) / span * 100
	}
	return segs
}

func formatStateDurationMs(ms int64) string {
	minutes := ms / 60000
	if minutes <= 0 {
		return "不足1分"
	}
	h := minutes / 60
	rem := minutes % 60
	if h > 0 {
		if rem > 0 {
			return fmt.Sprintf("%d时%d分", h, rem)
		}
		return fmt.Sprintf("%d时", h)
	}
	return fmt.Sprintf("%d分", minutes)
}

func HomeView(cx *core.Scope, app *AppState) core.Node {
	summary := core.NewSignalFunc(cx, teslamate.HomeSummary{}, nil)
	history := core.NewSignalFunc(cx, teslamate.CarStateHistory{}, nil)
	historyLoading := core.NewSignal(cx, true)
	historyErr := core.NewSignal(cx, "")
	helpOpen := core.NewSignal(cx, false)
	nowSig := core.NewSignal(cx, time.Now())

	initCarInfo := app.CarInfo.GetUntracked()
	initCarBytes, initCarExact := loadCachedOrEmbeddedCarImage(initCarInfo)
	carImgData := core.NewSignalFunc(cx, initCarBytes, nil)
	carObjPos, _ := core.ParseObjectPosition("left center")

	var disposed atomic.Bool
	var carFetchSeq atomic.Uint64
	stopClock := make(chan struct{})
	cx.Cleanup(func() {
		disposed.Store(true)
		close(stopClock)
	})

	updateCarPhoto := func(info teslamate.CarInfo) {
		if info.Empty() {
			return
		}
		app.SaveCarInfo(info)
		imgBytes, exact := loadCachedOrEmbeddedCarImage(info)
		if len(imgBytes) > 0 {
			carImgData.Set(imgBytes)
		}
		if exact {
			return
		}
		seq := carFetchSeq.Add(1)
		go func() {
			exactBytes, err := fetchExactCarImage(context.Background(), info)
			if err != nil || len(exactBytes) == 0 {
				return
			}
			cx.Post(func() {
				if disposed.Load() || carFetchSeq.Load() != seq {
					return
				}
				carImgData.Set(exactBytes)
			})
		}()
	}

	if !initCarInfo.Empty() && !initCarExact {
		updateCarPhoto(initCarInfo)
	}

	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopClock:
				return
			case t := <-ticker.C:
				cx.Post(func() {
					if !disposed.Load() {
						nowSig.Set(t)
					}
				})
			}
		}
	}()

	fetchSummary := func() {
		client := app.Client()
		go func() {
			data, err := client.FetchHomeSummary(context.Background())
			cx.Post(func() {
				if disposed.Load() {
					return
				}
				if err == nil {
					summary.Set(data)
				} else if data.State != "" || data.BatteryLevel > 0 || data.RangeKm > 0 || data.TotalKm > 0 || len(data.Monthly) > 0 || !data.Car.Empty() {
					summary.Set(data)
				}
				if !data.Car.Empty() {
					updateCarPhoto(data.Car)
				}
			})
		}()
	}

	fetchHistory := func() {
		client := app.Client()
		historyLoading.Set(true)
		historyErr.Set("")
		go func() {
			h, err := client.FetchCarStateHistory(context.Background())
			cx.Post(func() {
				if disposed.Load() {
					return
				}
				historyLoading.Set(false)
				if err != nil {
					historyErr.Set("车辆状态加载失败，请重试")
					return
				}
				history.Set(h)
			})
		}()
	}

	fetchSummary()
	fetchHistory()

	stateBadge := func(st string) (label string, fg, bg core.Color) {
		switch strings.ToLower(st) {
		case "offline":
			return "离线", core.RGB(0xef4444), core.RGB(0xfef2f2)
		case "online":
			return "在线", core.RGB(0x22c55e), core.RGB(0xf0fdf4)
		case "asleep":
			return "休眠", core.RGB(0xca8a04), core.RGB(0xfefce8)
		case "driving":
			return "行驶中", colBlue, colBlueSoft
		case "charging":
			return "充电中", colAmber, colAmberBg
		default:
			if st == "" {
				return "—", colMuted2, colDivider
			}
			return st, colMuted2, colDivider
		}
	}

	actionTile := func(testID, label, iconRel string, route RouteName) core.Node {
		return core.View{
			Role:    core.RoleButton,
			TestID:  testID,
			Label:   label,
			OnPress: func(core.PressEvent) { app.Push(Route{Name: route}) },
			Style: core.Style{
				FlexGrow:       1,
				FlexBasis:      core.Pt(0),
				Background:     colCard,
				CornerRadius:   12,
				BorderCurve:    core.BorderCurveContinuous,
				Shadows:        shadowCard,
				Padding:        core.Symmetric(10, 6),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Gap:            6,
				Active:         &core.Style{Opacity: core.Alpha(0.7)},
			},
			Children: []core.Node{
				svgIcon(iconRel, 24, 24),
				core.Text{Content: label, Style: core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, Color: colTextDark}},
			},
		}
	}

	wheelBox := func(label string, valFn func() float64) core.Node {
		return core.VStack(
			core.Style{
				FlexGrow:     1,
				FlexBasis:    core.Pt(0),
				Background:   colSubCard,
				CornerRadius: 9,
				BorderCurve:  core.BorderCurveContinuous,
				Padding:      core.Symmetric(11, 6),
				AlignItems:   core.AlignCenter,
				Gap:          4,
			},
			core.Text{Content: label, Style: core.Style{FontSize: 12, Color: colMuted2}},
			core.HStack(
				core.Style{AlignItems: core.AlignBaseline, Gap: 2},
				core.Text{
					ContentFunc: func() string { return fmt.Sprintf("%.1f", valFn()) },
					Style:       core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, FontVariant: core.FontTabularNums, Color: colGreenAlt},
				},
				core.Text{Content: "bar", Style: core.Style{FontSize: 10, Color: colMuted2}},
			),
		)
	}

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgHome,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			core.VStack(
				core.Style{Padding: core.Symmetric(10, 16), Gap: 14},
				// Top header: original usb.svg -> UsbConnect, Temate title, Refresh + setting.svg
				core.HStack(
					core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, MinHeight: core.Pt(44)},
					core.View{
						Role:    core.RoleButton,
						TestID:  "home-usb-btn",
						Label:   "连接U盘并查看行车记录仪",
						OnPress: func(core.PressEvent) { app.Push(Route{Name: RouteUsbConnect}) },
						Style: core.Style{
							MinWidth:       core.Pt(44),
							MinHeight:      core.Pt(44),
							CornerRadius:   10,
							AlignItems:     core.AlignStart,
							JustifyContent: core.JustifyCenter,
							Active:         &core.Style{Opacity: core.Alpha(0.65)},
						},
						Children: []core.Node{svgIcon("home/usb.svg", 24, 24)},
					},
					core.Text{TestID: "home-title", Content: "Temate", Style: core.Style{FontSize: 18, FontWeight: core.FontWeightMedium, Color: colText}},
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, Gap: 4},
						core.View{
							Role:    core.RoleButton,
							Label:   "刷新数据",
							OnPress: func(core.PressEvent) { fetchSummary(); fetchHistory() },
							Style:   core.Style{MinWidth: core.Pt(36), MinHeight: core.Pt(44), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Active: &core.Style{Opacity: core.Alpha(0.65)}},
							Children: []core.Node{
								core.Icon{SVGFunc: lucide.RefreshCw, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: colMuted2}},
							},
						},
						core.View{
							Role:    core.RoleButton,
							TestID:  "home-setting-btn",
							Label:   "设置",
							OnPress: func(core.PressEvent) { app.Push(Route{Name: RouteSetting}) },
							Style:   core.Style{MinWidth: core.Pt(36), MinHeight: core.Pt(44), AlignItems: core.AlignEnd, JustifyContent: core.JustifyCenter, Active: &core.Style{Opacity: core.Alpha(0.65)}},
							Children: []core.Node{svgIcon("home/setting.svg", 24, 24)},
						},
					),
				),

				// Car Status Hero Card — matches HomeView.vue layout while giving the top timer pill full width on mobile
				core.VStack(
					core.Style{
						Background:   colCard,
						Gradients:    []core.Gradient{core.LinearGradient(180, core.RGB(0xebeffe), colCard)},
						CornerRadius: 16,
						BorderCurve:  core.BorderCurveContinuous,
						Shadows:      shadowCard,
						Padding:      core.All(16),
						Gap:          12,
						MinHeight:    core.Pt(180),
					},
					// Top Row: Park Time + State Badge (left) and Inside/Outside Temps (right, left-aligned within right block)
					core.HStack(
						core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifySpaceBetween, Gap: 8},
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 8, FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)},
							core.HStack(
								core.Style{
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifyCenter,
									FlexShrink:     core.Shrink(1),
									MinWidth:       core.Pt(0),
									Gap:            4,
									Background:     core.RGBA(0xffffff, 0.60),
									Padding:        core.Symmetric(4, 10),
									CornerRadius:   999,
								},
								svgIcon("home/p.svg", 16, 16),
								core.Text{
									ContentFunc: func() string {
										s := summary.Get()
										if !s.HasStateStart {
											return "0 秒"
										}
										diff := max(int64(0), int64(nowSig.Get().Sub(s.StateStartTime).Seconds()))
										h := diff / 3600
										m := (diff % 3600) / 60
										sec := diff % 60
										var parts []string
										if h > 0 {
											parts = append(parts, fmt.Sprintf("%d 小时", h))
										}
										if m > 0 {
											parts = append(parts, fmt.Sprintf("%d 分", m))
										}
										parts = append(parts, fmt.Sprintf("%d 秒", sec))
										return strings.Join(parts, " ")
									},
									MaxLines:             1,
									AdjustsFontSizeToFit: true,
									MinimumFontScale:     0.78,
									Style: core.Style{
										FontSize:    12,
										FontWeight:  core.FontWeightMedium,
										FontVariant: core.FontTabularNums,
										WhiteSpace:  core.WhiteSpaceNoWrap,
										Color:       colTextDark,
									},
								},
							),
							core.Dynamic(func(*core.Scope) core.Node {
								lbl, fg, bg := stateBadge(summary.Get().State)
								return core.View{
									Style: core.Style{
										FlexShrink:   core.NoShrink,
										Background:   bg,
										CornerRadius: 999,
										Padding:      core.Symmetric(4, 8),
									},
									Children: []core.Node{
										core.Text{
											Content:  lbl,
											MaxLines: 1,
											Style:    core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, WhiteSpace: core.WhiteSpaceNoWrap, Color: fg},
										},
									},
								}
							}),
						),
						core.VStack(
							core.Style{AlignItems: core.AlignStart, FlexShrink: core.NoShrink, Gap: 4},
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 4},
								core.SVGView{SVG: assetSVG("home/temperature.svg"), Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Opacity: core.Alpha(0.6)}},
								core.Text{
									ContentFunc: func() string { return fmt.Sprintf("车内 %d°C", summary.Get().InsideTempC) },
									MaxLines:    1,
									Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, WhiteSpace: core.WhiteSpaceNoWrap, Color: core.RGB(0x4b5563)},
								},
							),
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 4},
								core.SVGView{SVG: assetSVG("home/temperature.svg"), Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), Opacity: core.Alpha(0.6)}},
								core.Text{
									ContentFunc: func() string { return fmt.Sprintf("车外 %d°C", summary.Get().OutsideTempC) },
									MaxLines:    1,
									Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, WhiteSpace: core.WhiteSpaceNoWrap, Color: core.RGB(0x4b5563)},
								},
							),
						),
					),

					// Lower Area: Car photo + Today's mileage pill (left), Battery & Range cards (right, above version)
					core.HStack(
						core.Style{FlexGrow: 1, AlignItems: core.AlignStretch, JustifyContent: core.JustifySpaceBetween, Gap: 8},
						core.VStack(
							core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), JustifyContent: core.JustifySpaceBetween, Gap: 6},
							core.View{
								Style: core.Style{
									Height:         core.Pt(88),
									Width:          core.Pct(100),
									JustifyContent: core.JustifyCenter,
									AlignItems:     core.AlignStart,
								},
								Children: []core.Node{
									core.Show{
										When: func() bool { return len(carImgData.Get()) > 0 },
										Then: func(*core.Scope) core.Node {
											return core.Image{
												TestID:       "home-car-image",
												SourceFunc:   func() core.ImageSource { return core.ImageSource{Data: carImgData.Get()} },
												ResizeMode:   core.Contain,
												FadeDuration: 150 * time.Millisecond,
												Style: core.Style{
													Width:          core.Pct(100),
													MaxWidth:       core.Pt(196),
													Height:         core.Pt(88),
													ObjectPosition: carObjPos,
												},
											}
										},
									},
								},
							},
							core.HStack(
								core.Style{
									AlignItems:   core.AlignCenter,
									AlignSelf:    core.AlignStart,
									Gap:          6,
									Background:   core.RGBA(0x1f2937, 0.90),
									Shadows:      shadowPill,
									Padding:      core.Symmetric(6, 12),
									CornerRadius: 999,
								},
								svgIcon("home/today_dist.svg", 14, 14),
								core.Text{
									ContentFunc:          func() string { return fmt.Sprintf("今日行程 %.1fkm", summary.Get().TodayKm) },
									MaxLines:             1,
									AdjustsFontSizeToFit: true,
									MinimumFontScale:     0.85,
									Style:                core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, WhiteSpace: core.WhiteSpaceNoWrap, Color: colCard},
								},
							),
						),
						core.VStack(
							core.Style{Width: core.Pt(148), MinWidth: core.Pt(148), FlexShrink: core.NoShrink, JustifyContent: core.JustifyStart, Padding: core.Edges{Top: 6}},
							core.HStack(
								core.Style{Gap: 8},
								core.VStack(
									core.Style{
										FlexGrow:       1,
										FlexBasis:      core.Pt(0),
										MinWidth:       core.Pt(0),
										Background:     colCard,
										CornerRadius:   12,
										BorderCurve:    core.BorderCurveContinuous,
										BorderWidth:    1,
										BorderColor:    core.RGB(0xf3f4f6),
										Shadows:        shadowCard,
										Padding:        core.All(8),
										JustifyContent: core.JustifyCenter,
										Gap:            4,
									},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 4},
										svgIcon("home/battery.svg", 14, 14),
										core.Text{Content: "电量", MaxLines: 1, Style: core.Style{FontSize: 10, WhiteSpace: core.WhiteSpaceNoWrap, Color: core.RGB(0x6b7280)}},
									),
									core.Text{
										ContentFunc:          func() string { return fmt.Sprintf("%d%%", summary.Get().BatteryLevel) },
										MaxLines:             1,
										AdjustsFontSizeToFit: true,
										MinimumFontScale:     0.75,
										Style:                core.Style{FontSize: 14, FontWeight: core.FontWeightBold, FontVariant: core.FontTabularNums, WhiteSpace: core.WhiteSpaceNoWrap, Color: colTextDark},
									},
								),
								core.VStack(
									core.Style{
										FlexGrow:       1,
										FlexBasis:      core.Pt(0),
										MinWidth:       core.Pt(0),
										Background:     colCard,
										CornerRadius:   12,
										BorderCurve:    core.BorderCurveContinuous,
										BorderWidth:    1,
										BorderColor:    core.RGB(0xf3f4f6),
										Shadows:        shadowCard,
										Padding:        core.All(8),
										JustifyContent: core.JustifyCenter,
										Gap:            4,
									},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 4},
										svgIcon("home/endurance.svg", 14, 14),
										core.Text{Content: "续航", MaxLines: 1, Style: core.Style{FontSize: 10, WhiteSpace: core.WhiteSpaceNoWrap, Color: core.RGB(0x6b7280)}},
									),
									core.Text{
										ContentFunc:          func() string { return fmt.Sprintf("%dkm", summary.Get().RangeKm) },
										MaxLines:             1,
										AdjustsFontSizeToFit: true,
										MinimumFontScale:     0.75,
										Style:                core.Style{FontSize: 14, FontWeight: core.FontWeightBold, FontVariant: core.FontTabularNums, WhiteSpace: core.WhiteSpaceNoWrap, Color: colTextDark},
									},
								),
							),
						),
					),

					// Absolute bottom-right firmware version
					core.Text{
						ContentFunc: func() string { return summary.Get().Version },
						MaxLines:    1,
						Style: core.Style{
							Position:    core.Absolute,
							Bottom:      core.Pt(12),
							Right:       core.Pt(12),
							FontSize:    10,
							FontVariant: core.FontTabularNums,
							WhiteSpace:  core.WhiteSpaceNoWrap,
							Color:       core.RGB(0xd1d5db),
						},
					},
				),

				// 4 Action Grid Buttons with original colorful Temate SVGs
				core.HStack(
					core.Style{Gap: 8},
					actionTile("action-trip-report", "行程报告", "home/journey_report.svg", RouteTripReport),
					actionTile("action-trip-record", "行程记录", "home/journey_record.svg", RouteTripRecord),
					actionTile("action-charge-record", "充电记录", "home/recharge.svg", RouteChargeRecord),
					actionTile("action-park-record", "停车记录", "home/park.svg", RouteParkRecord),
				),

				// 24h Vehicle State History Card
				whiteCard(16,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						core.Text{Content: "近24小时车辆状态", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: colTextDark}},
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 8},
							core.Dynamic(func(*core.Scope) core.Node {
								if historyLoading.Get() || historyErr.Get() != "" {
									return core.Group{}
								}
								segs := buildHistorySegments(history.Get())
								latest := "unknown"
								if len(segs) > 0 {
									latest = segs[len(segs)-1].State
								}
								info := lookupStateInfo(latest)
								return core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 5},
									core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: info.Color}},
									core.Text{Content: info.Label, Style: core.Style{FontSize: 12, Color: colMuted2}},
								)
							}),
							core.View{
								Role:    core.RoleButton,
								Label:   "车辆状态说明",
								OnPress: func(core.PressEvent) { helpOpen.Set(true) },
								Style: core.Style{
									Width:          core.Pt(22),
									Height:         core.Pt(22),
									CornerRadius:   11,
									Background:     colDivider,
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifyCenter,
									Active:         &core.Style{Opacity: core.Alpha(0.7)},
								},
								Children: []core.Node{
									core.Text{Content: "?", Style: core.Style{FontSize: 12, FontWeight: core.FontWeightSemibold, Color: colMuted2}},
								},
							},
						),
					),
					core.Dynamic(func(*core.Scope) core.Node {
						if historyLoading.Get() {
							return core.VStack(
								core.Style{Gap: 14, Padding: core.Edges{Top: 4}},
								skeletonBox(core.Pct(100), 14, 7),
								skeletonBox(core.Pct(65), 12, 6),
							)
						}
						if msg := historyErr.Get(); msg != "" {
							return core.HStack(
								core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
								core.Text{Content: msg, Style: core.Style{FontSize: 12, Color: colRed, FlexGrow: 1}},
								ui.Button{Text: "重试", Variant: ui.ButtonSecondary, OnPress: fetchHistory},
							)
						}
						segs := buildHistorySegments(history.Get())
						if len(segs) == 0 {
							return core.Text{Content: "暂无近24小时车辆状态数据", Style: core.Style{FontSize: 12, Color: colMuted}}
						}
						bars := make([]core.Node, 0, len(segs))
						durations := make(map[string]int64)
						for _, seg := range segs {
							info := lookupStateInfo(seg.State)
							durations[seg.State] += seg.EndMs - seg.StartMs
							bars = append(bars, core.View{
								Style: core.Style{
									Width:      core.Pct(float32(seg.Width)),
									Height:     core.Pct(100),
									Background: info.Color,
								},
							})
						}
						var legendItems []core.Node
						for _, def := range historyStateDefs {
							if d := durations[def.Key]; d > 0 {
								legendItems = append(legendItems, core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 5},
									core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: def.Color}},
									core.Text{Content: def.Label, Style: core.Style{FontSize: 12, Color: colTextDark}},
									core.Text{Content: formatStateDurationMs(d), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colMuted2}},
								))
							}
						}
						return core.VStack(
							core.Style{Gap: 9},
							core.HStack(
								core.Style{Height: core.Pt(14), CornerRadius: 7, Overflow: core.Hidden, Background: colDivider},
								bars...,
							),
							core.HStack(
								core.Style{JustifyContent: core.JustifySpaceBetween},
								core.Text{Content: "24小时前", Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colMuted}},
								core.Text{Content: "18小时前", Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colMuted}},
								core.Text{Content: "12小时前", Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colMuted}},
								core.Text{Content: "6小时前", Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colMuted}},
								core.Text{Content: "现在", Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colMuted}},
							),
							core.HStack(core.Style{Wrap: core.Wrap, Gap: 12}, legendItems...),
						)
					}),
				),

				// Location & Total Mileage Card with location.svg & total_dist.svg
				whiteCard(16,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 8},
							svgIcon("home/location.svg", 20, 20),
							core.Text{Content: "车辆位置", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: colTextDark}},
						),
						core.Text{
							ContentFunc: func() string {
								s := summary.Get()
								if !s.HasLocation {
									return ""
								}
								return s.LocationTime.Format("01-02 15:04")
							},
							Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colMuted},
						},
					),
					core.Text{
						ContentFunc: func() string {
							s := summary.Get()
							if !s.HasLocation {
								return "暂无位置记录"
							}
							return fmt.Sprintf("纬度 %.5f · 经度 %.5f", s.Latitude, s.Longitude)
						},
						Style: core.Style{FontSize: 13, FontVariant: core.FontTabularNums, Color: colMuted2},
					},
					hDivider(),
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Padding: core.Edges{Top: 4}},
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 8},
							svgIcon("home/total_dist.svg", 20, 20),
							core.Text{Content: "总里程", Style: core.Style{FontSize: 14, Color: colMuted2}},
						),
						core.Text{
							ContentFunc: func() string { return fmt.Sprintf("%.1f km", summary.Get().TotalKm) },
							Style:       core.Style{FontSize: 18, FontWeight: core.FontWeightSemibold, FontVariant: core.FontTabularNums, Color: colTextDark},
						},
					),
				),

				// Tire Pressure Summary Card with tyre.svg
				core.View{
					Role:    core.RoleButton,
					TestID:  "home-tire-card",
					Label:   "查看胎压状态详情",
					OnPress: func(core.PressEvent) { app.Push(Route{Name: RouteTirePressure}) },
					Style: core.Style{
						Background:   colCard,
						CornerRadius: 13,
						BorderCurve:  core.BorderCurveContinuous,
						Shadows:      shadowCard,
						Padding:      core.All(16),
						Gap:          12,
						Active:       &core.Style{Opacity: core.Alpha(0.75)},
					},
					Children: []core.Node{
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 8},
								svgIcon("home/tyre.svg", 20, 20),
								core.Text{Content: "胎压状态", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: colTextDark}},
							),
							core.View{
								Style: core.Style{Background: colAmberBg, CornerRadius: 5, Padding: core.Symmetric(3, 8)},
								Children: []core.Node{
									core.Text{Content: "标准胎压2.9", Style: core.Style{FontSize: 11, FontWeight: core.FontWeightMedium, Color: colAmber}},
								},
							},
						),
						core.HStack(
							core.Style{Gap: 8},
							wheelBox("左前", func() float64 { return summary.Get().TireFL }),
							wheelBox("右前", func() float64 { return summary.Get().TireFR }),
							wheelBox("左后", func() float64 { return summary.Get().TireRL }),
							wheelBox("右后", func() float64 { return summary.Get().TireRR }),
						),
						core.HStack(
							core.Style{JustifyContent: core.JustifyEnd},
							core.Text{Content: "点击查看胎压详情 >", Style: core.Style{FontSize: 12, Color: colMuted}},
						),
					},
				},

				// 6-Month Mileage Card with month_dist.svg
				whiteCard(16,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 8},
							svgIcon("home/month_dist.svg", 20, 20),
							core.Text{Content: "月度里程", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: colTextDark}},
						),
						core.Text{Content: "最近6个月", Style: core.Style{FontSize: 12, Color: colMuted}},
					),
					core.Dynamic(func(*core.Scope) core.Node {
						months := summary.Get().Monthly
						if len(months) == 0 {
							return core.Text{Content: "暂无月度里程数据", Style: core.Style{FontSize: 12, Color: colMuted}}
						}
						maxDist := 0.0
						totalDist := 0.0
						for _, m := range months {
							if m.DistanceKm > maxDist {
								maxDist = m.DistanceKm
							}
							totalDist += m.DistanceKm
						}
						avgDist := math.Round(totalDist / float64(len(months)))
						rows := make([]core.Node, 0, len(months)+2)
						for _, m := range months {
							pct := float32(0)
							if maxDist > 0 {
								pct = float32(m.DistanceKm / maxDist * 100)
							}
							rows = append(rows, core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 10},
								core.Text{Content: m.MonthLabel, Style: core.Style{Width: core.Pt(38), FontSize: 12, FontVariant: core.FontTabularNums, Color: colMuted2}},
								core.View{
									Style: core.Style{FlexGrow: 1, Height: core.Pt(8), CornerRadius: 4, Background: colDivider, Overflow: core.Hidden},
									Children: []core.Node{
										core.View{Style: core.Style{Width: core.Pct(pct), Height: core.Pct(100), Background: colBlue, CornerRadius: 4}},
									},
								},
								core.Text{Content: fmt.Sprintf("%.0f km", m.DistanceKm), Style: core.Style{Width: core.Pt(64), FontSize: 12, FontVariant: core.FontTabularNums, Color: colTextDark}},
							))
						}
						rows = append(rows,
							hDivider(),
							core.HStack(
								core.Style{JustifyContent: core.JustifySpaceBetween, Padding: core.Edges{Top: 4}},
								core.VStack(
									core.Style{Gap: 3},
									core.Text{Content: "半年总里程", Style: core.Style{FontSize: 12, Color: colMuted}},
									core.Text{Content: fmt.Sprintf("%.0f km", totalDist), Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, FontVariant: core.FontTabularNums, Color: colTextDark}},
								),
								core.VStack(
									core.Style{Gap: 3, AlignItems: core.AlignEnd},
									core.Text{Content: "平均月里程", Style: core.Style{FontSize: 12, Color: colMuted}},
									core.Text{Content: fmt.Sprintf("%.0f km", avgDist), Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, FontVariant: core.FontTabularNums, Color: colTextDark}},
								),
							),
						)
						return core.VStack(core.Style{Gap: 10}, rows...)
					}),
				),

				// State Help Dialog
				ui.Dialog{
					Open:         helpOpen.Get,
					OnOpenChange: func(open bool, _ base.Reason) { helpOpen.Set(open) },
					Title:        "车辆状态说明",
					Children: func() []core.Node {
						items := make([]core.Node, 0, len(historyStateDefs))
						for _, info := range historyStateDefs {
							items = append(items, core.VStack(
								core.Style{Gap: 3},
								core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 8},
									core.View{Style: core.Style{Width: core.Pt(8), Height: core.Pt(8), CornerRadius: 4, Background: info.Color}},
									core.Text{Content: info.Label, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold, Color: colTextDark}},
								),
								core.Text{Content: info.Desc, Style: core.Style{FontSize: 12, Color: colMuted2, Padding: core.Edges{Left: 16}}},
							))
						}
						return items
					}(),
					Footer: []core.Node{
						ui.Button{Text: "关闭", OnPress: func() { helpOpen.Set(false) }},
					},
				},
			),
		},
	}
}
