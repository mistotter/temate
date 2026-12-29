package main

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/teslamate"
)

func TripStatisticsView(cx *core.Scope, app *AppState, driveID int64) core.Node {
	stats := core.NewSignalFunc(cx, (*teslamate.TripStatistics)(nil), nil)
	loading := core.NewSignal(cx, true)
	errMsg := core.NewSignal(cx, "")

	var disposed atomic.Bool
	cx.Cleanup(func() { disposed.Store(true) })

	fetch := func() {
		loading.Set(true)
		errMsg.Set("")
		client := app.Client()
		go func() {
			data, err := client.FetchTripStatistics(context.Background(), driveID)
			cx.Post(func() {
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("行程数据加载失败，请重试")
					return
				}
				stats.Set(data)
			})
		}()
	}

	fetch()

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colCard,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("行程记录", "行程数据统计", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 12},
				core.Dynamic(func(*core.Scope) core.Node {
					if loading.Get() {
						return tripStatisticsSkeleton()
					}
					if msg := errMsg.Get(); msg != "" {
						return errorCard(msg, fetch)
					}
					s := stats.Get()
					if s == nil {
						return emptyCard("未找到这条行程记录")
					}

					var usedRange *float64
					if s.RangeStartKm != nil && s.RangeEndKm != nil {
						v := *s.RangeStartKm - *s.RangeEndKm
						usedRange = &v
					}
					var achievement *float64
					if s.DistanceKm != nil && usedRange != nil && *usedRange > 0 {
						v := *s.DistanceKm / *usedRange * 100
						achievement = &v
					}

					summaryText := fmt.Sprintf(
						"电量从%s到%s，行驶%s，平均速度%s，能耗%s，消耗电量%s，续航达成率%s。",
						fmtOptFloat(s.BatteryStart, 0, "%"),
						fmtOptFloat(s.BatteryEnd, 0, "%"),
						fmtOptFloat(s.DistanceKm, 1, " km"),
						fmtOptFloat(s.AvgSpeedKm, 1, " km/h"),
						fmtOptFloat(s.EfficiencyWhKm, 1, " Wh/km"),
						fmtOptFloat(s.ConsumptionKWh, 2, " kWh"),
						fmtOptFloat(achievement, 1, "%"),
					)

					startAddr := s.StartAddress
					if startAddr == "" {
						startAddr = "暂无起点地址"
					}
					endAddr := s.EndAddress
					if endAddr == "" {
						endAddr = "暂无终点地址"
					}

					type metricCard struct {
						label       string
						iconRel     string
						border      core.Color
						val         string
						endVal      string
						leadingIcon string
						betweenIcon string
					}
					cBlue := core.RGB(0xd7e7ff)
					cGreen := core.RGB(0xccebd7)
					cOrange := core.RGB(0xf9dfca)
					cRed := core.RGB(0xf8d4d1)
					cPink := core.RGB(0xf4d5f8)
					cPurple := core.RGB(0xe4d9fa)
					cYellow := core.RGB(0xf8e7bd)

					metrics := []metricCard{
						{label: "行驶时间", iconRel: "trip/record/duration.svg", border: cBlue, val: fmtOptFloat(s.DurationMin, 0, "分钟")},
						{label: "行驶距离", iconRel: "trip/record/distance.svg", border: cGreen, val: fmtOptFloat(s.DistanceKm, 1, " km")},
						{label: "平均速度", iconRel: "trip/record/speed_average.svg", border: cOrange, val: fmtOptFloat(s.AvgSpeedKm, 0, " km/h")},
						{label: "最高速度", iconRel: "trip/record/speed_max.svg", border: cRed, val: fmtOptFloat(s.MaxSpeedKm, 0, " km/h")},
						{label: "电池电量", iconRel: "trip/record/battery_purple.svg", border: cPink, val: fmtOptFloat(s.BatteryStart, 0, "%"), endVal: fmtOptFloat(s.BatteryEnd, 0, "%"), betweenIcon: "trip/record/arrow.svg"},
						{label: "消耗电量", iconRel: "trip/record/energy.svg", border: cYellow, val: fmtOptFloat(s.ConsumptionKWh, 2, " kWh")},
						{label: "能耗", iconRel: "trip/record/efficiency.svg", border: cBlue, val: fmtOptFloat(s.EfficiencyWhKm, 1, " Wh/km")},
						{label: "室外温度", iconRel: "trip/record/temperature.svg", border: cBlue, val: fmtOptFloat(s.OutsideTempC, 1, "°C")},
						{label: "最大功率", iconRel: "trip/record/power.svg", border: cPurple, val: fmtOptFloat(s.PowerMaxKW, 0, " kW")},
						{label: "动能回收", iconRel: "trip/record/regeneration.svg", border: cGreen, val: fmtOptFloat(s.RecoveredKWh, 2, " kWh")},
						{label: "急加速/急减速", iconRel: "trip/record/acceleration.svg", border: cPink, val: "—"},
						{label: "驾驶评分", iconRel: "trip/record/score.svg", border: cYellow, val: "—"},
						{label: "海拔变化", iconRel: "trip/record/elevation.svg", border: cOrange, val: fmtOptFloat(s.ElevationUpM, 0, ""), endVal: fmtOptFloat(s.ElevationDownM, 0, " m"), leadingIcon: "trip/record/arrow_up.svg", betweenIcon: "trip/record/arrow_down.svg"},
						{label: "表显续航变化", iconRel: "trip/record/rated_range.svg", border: cPurple, val: fmtOptFloat(s.RangeStartKm, 0, ""), endVal: fmtOptFloat(s.RangeEndKm, 0, " km"), betweenIcon: "trip/record/arrow.svg"},
						{label: "消耗里程", iconRel: "trip/record/range_used.svg", border: cRed, val: fmtOptFloat(usedRange, 1, " km")},
						{label: "续航达成率", iconRel: "trip/record/range_achievement.svg", border: cYellow, val: fmtOptFloat(achievement, 1, "%")},
						{label: "起点", iconRel: "trip/record/start_green.svg", border: cGreen, val: startAddr},
						{label: "终点", iconRel: "trip/record/end_blue.svg", border: cBlue, val: endAddr},
					}

					var gridRows []core.Node
					for i := 0; i < len(metrics); i += 3 {
						var cols []core.Node
						for j := i; j < i+3 && j < len(metrics); j++ {
							m := metrics[j]
							var valNodes []core.Node
							if m.leadingIcon != "" {
								valNodes = append(valNodes, svgIcon(m.leadingIcon, 11, 11))
							}
							valNodes = append(valNodes, core.Text{Content: m.val, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}})
							if m.endVal != "" {
								if m.betweenIcon != "" {
									valNodes = append(valNodes, svgIcon(m.betweenIcon, 11, 11))
								}
								valNodes = append(valNodes, core.Text{Content: m.endVal, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}})
							}
							cols = append(cols, core.VStack(
								core.Style{
									FlexGrow:     1,
									FlexBasis:    core.Pt(0),
									MinHeight:    core.Pt(68),
									Background:   colBgPage,
									CornerRadius: 10,
									BorderCurve:  core.BorderCurveContinuous,
									BorderWidth:  1,
									BorderColor:  m.border,
									Padding:      core.Symmetric(8, 10),
									Gap:          4,
								},
								svgIcon(m.iconRel, 14, 14),
								core.Text{Content: m.label, Style: core.Style{FontSize: 11, Color: colMuted}},
								core.HStack(core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap}, valNodes...),
							))
						}
						gridRows = append(gridRows, core.HStack(core.Style{Gap: 8}, cols...))
					}

					return core.VStack(
						core.Style{Gap: 12},
						// Summary banner with evaluation.svg
						core.VStack(
							core.Style{
								Background:   core.RGB(0xf5f1f8),
								BorderWidth:  1,
								BorderColor:  core.RGB(0xf0dfff),
								CornerRadius: 12,
								BorderCurve:  core.BorderCurveContinuous,
								Padding:      core.Symmetric(10, 12),
								Gap:          5,
							},
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 5},
								svgIcon("trip/record/evaluation.svg", 13, 13),
								core.Text{Content: "驾驶数据摘要", Style: core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, Color: colText}},
							),
							core.Text{Content: summaryText, Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted}},
						),
						core.VStack(core.Style{Gap: 8}, gridRows...),
						core.Text{Content: "急加速/急减速、驾驶评分暂无统计来源。", Style: core.Style{FontSize: 10, Color: colMuted}},
						core.VStack(
							core.Style{Gap: 8, Padding: core.Edges{Top: 6}},
							core.Text{Content: "数据曲线", Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, Color: colText}},
							TripDataChart(cx, s.Curve),
						),
					)
				}),
			),
		},
	}
}
