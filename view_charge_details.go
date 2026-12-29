package main

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/teslamate"
)

func ChargeDetailsView(cx *core.Scope, app *AppState, chargeID int64) core.Node {
	details := core.NewSignalFunc(cx, (*teslamate.ChargeDetails)(nil), nil)
	loading := core.NewSignal(cx, true)
	errMsg := core.NewSignal(cx, "")

	var disposed atomic.Bool
	cx.Cleanup(func() { disposed.Store(true) })

	fetch := func() {
		loading.Set(true)
		errMsg.Set("")
		client := app.Client()
		go func() {
			data, err := client.FetchChargeDetails(context.Background(), chargeID)
			cx.Post(func() {
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("充电详情加载失败，请重试")
					return
				}
				details.Set(data)
			})
		}()
	}

	fetch()

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgPage,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("充电记录", "充电详情", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 10},
				core.Dynamic(func(*core.Scope) core.Node {
					if loading.Get() {
						return chargeDetailsSkeleton()
					}
					if msg := errMsg.Get(); msg != "" {
						return errorCard(msg, fetch)
					}
					d := details.Get()
					if d == nil {
						return emptyCard("未找到这条充电记录")
					}

					var maxSpeed *float64
					for i := 1; i < len(d.Curve); i++ {
						prev, cur := d.Curve[i-1], d.Curve[i]
						if prev.RangeKm == nil || cur.RangeKm == nil || cur.TimeMs <= prev.TimeMs {
							continue
						}
						added := *cur.RangeKm - *prev.RangeKm
						if added < 0 {
							continue
						}
						sp := added * 3_600_000 / float64(cur.TimeMs-prev.TimeMs)
						if maxSpeed == nil || sp > *maxSpeed {
							v := sp
							maxSpeed = &v
						}
					}

					durStr := "—"
					if d.Summary.DurationMin != nil {
						m := int(math.Round(*d.Summary.DurationMin))
						if h := m / 60; h > 0 {
							durStr = fmt.Sprintf("%dh%dm", h, m%60)
						} else {
							durStr = fmt.Sprintf("%dm", m)
						}
					}

					type procMetric struct {
						label   string
						iconRel string
						val     string
						endVal  string
					}
					procMetrics := []procMetric{
						{"实际充电量", "trip/record/energy.svg", fmtOptFloat(d.Summary.EnergyUsed, 2, " kWh"), ""},
						{"最大充电速度", "trip/charge/speed_max_blue.svg", fmtOptFloat(maxSpeed, 1, " km/h"), ""},
						{"最大功率", "trip/record/speed_max.svg", fmtOptFloat(d.Summary.MaxPowerKW, 1, " kW"), ""},
						{"续航变化", "trip/charge/range_change.svg", fmtOptFloat(d.Summary.StartRangeKm, 0, ""), fmtOptFloat(d.Summary.EndRangeKm, 0, " km")},
						{"电量变化", "trip/record/battery_purple.svg", fmtOptFloat(d.Summary.BatteryStart, 0, "%"), fmtOptFloat(d.Summary.BatteryEnd, 0, "%")},
						{"充电时长", "trip/charge/duration_indigo.svg", durStr, ""},
					}
					var procRows []core.Node
					for i := 0; i < len(procMetrics); i += 3 {
						var cols []core.Node
						for j := i; j < i+3 && j < len(procMetrics); j++ {
							pm := procMetrics[j]
							valNodes := []core.Node{
								core.Text{Content: pm.val, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
							}
							if pm.endVal != "" {
								valNodes = append(valNodes,
									svgIcon("trip/record/arrow.svg", 12, 12),
									core.Text{Content: pm.endVal, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
								)
							}
							cols = append(cols, core.VStack(
								core.Style{
									FlexGrow:     1,
									FlexBasis:    core.Pt(0),
									Background:   colCard,
									CornerRadius: 10,
									BorderCurve:  core.BorderCurveContinuous,
									Shadows:      shadowMetric,
									Padding:      core.Symmetric(9, 10),
									Gap:          4,
								},
								svgIcon(pm.iconRel, 15, 15),
								core.Text{Content: pm.label, Style: core.Style{FontSize: 11, Color: colMuted2}},
								core.HStack(core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap}, valNodes...),
							))
						}
						procRows = append(procRows, core.HStack(core.Style{Gap: 8}, cols...))
					}

					var progressSteps []core.Node
					n := min(7, len(d.Curve))
					for i := 0; i < n; i++ {
						idx := 0
						if n > 1 {
							idx = int(math.Round(float64(i) * float64(len(d.Curve)-1) / float64(n-1)))
						}
						pt := d.Curve[idx]
						progressSteps = append(progressSteps, core.VStack(
							core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), AlignItems: core.AlignCenter, Gap: 4},
							core.Text{Content: time.UnixMilli(pt.TimeMs).Local().Format("15:04"), Style: core.Style{FontSize: 10, FontVariant: core.FontTabularNums, Color: colMuted2}},
							core.View{Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), CornerRadius: 7, Background: colBlue, BorderWidth: 3.5, BorderColor: core.RGB(0xd5e8ff)}},
							core.View{Style: core.Style{Width: core.Pt(1), Height: core.Pt(22), Background: core.RGB(0xd5e8ff)}},
							core.Text{Content: fmtOptFloat(pt.Power, 1, "kW"), Style: core.Style{FontSize: 10, FontVariant: core.FontTabularNums, Color: colMuted2}},
							core.Text{Content: fmtOptFloat(pt.Battery, 0, "%"), Style: core.Style{FontSize: 10, FontVariant: core.FontTabularNums, Color: core.RGB(0x18c355)}},
						))
					}

					return core.VStack(
						core.Style{Gap: 10},
						// Overview card + chart
						whiteCard(16,
							core.Text{Content: fmtTimeRangeMs(d.Summary.StartMs, d.Summary.EndMs, " – "), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colMuted2}},
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 18, Padding: core.Symmetric(8, 0)},
								core.VStack(
									core.Style{FlexGrow: 1, Gap: 3},
									core.Text{Content: "充入电量", Style: core.Style{FontSize: 12, Color: colMuted2}},
									core.Text{Content: fmtOptFloat(d.Summary.EnergyAdded, 1, " kWh"), Style: core.Style{FontSize: 18, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, Color: colText}},
								),
								core.View{Style: core.Style{Width: core.Pt(1), Height: core.Pt(24), Background: core.RGB(0xdedee1)}},
								core.VStack(
									core.Style{FlexGrow: 1, Gap: 3},
									core.Text{Content: "充入里程", Style: core.Style{FontSize: 12, Color: colMuted2}},
									core.Text{Content: fmtOptFloat(d.Summary.RangeAddedKm, 1, " km"), Style: core.Style{FontSize: 18, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, Color: colText}},
								),
							),
							ChargeDataChart(cx, d.Curve),
						),
						// Process metrics card with real SVG icons
						whiteCard(16,
							core.Text{Content: "充电过程数据", Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colText}},
							core.VStack(core.Style{Gap: 8}, procRows...),
							core.Text{Content: "充电速度按相邻续航采样计算。", Style: core.Style{FontSize: 10, Color: colMuted}},
						),
						// Charge progress timeline
						whiteCard(16,
							core.Text{Content: "充电进程", Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colText}},
							func() core.Node {
								if len(progressSteps) == 0 {
									return core.Text{Content: "暂无充电进程采样", Style: core.Style{FontSize: 12, Color: colMuted}}
								}
								return core.HStack(core.Style{Gap: 4, Padding: core.Edges{Top: 6}}, progressSteps...)
							}(),
						),
					)
				}),
			),
		},
	}
}
