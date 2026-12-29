package main

import (
	"context"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

func TripRecordView(cx *core.Scope, app *AppState) core.Node {
	const pageSize = 20

	trips := core.NewSignalFunc(cx, []teslamate.TripRecordItem(nil), nil)
	loading := core.NewSignal(cx, true)
	finished := core.NewSignal(cx, false)
	errMsg := core.NewSignal(cx, "")

	var fetching atomic.Bool
	var disposed atomic.Bool
	cx.Cleanup(func() { disposed.Store(true) })

	fetchMore := func() {
		if finished.GetUntracked() || !fetching.CompareAndSwap(false, true) {
			return
		}
		loading.Set(true)
		errMsg.Set("")
		offset := len(trips.GetUntracked())
		client := app.Client()
		go func() {
			list, err := client.FetchTripRecords(context.Background(), offset, pageSize)
			cx.Post(func() {
				fetching.Store(false)
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("行程记录加载失败，请重试")
					return
				}
				trips.Update(func(prev []teslamate.TripRecordItem) []teslamate.TripRecordItem {
					return append(append([]teslamate.TripRecordItem(nil), prev...), list...)
				})
				if len(list) < pageSize {
					finished.Set(true)
				}
			})
		}()
	}

	fetchMore()

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgPage,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("Temate", "行程记录", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 10},
				core.Dynamic(func(*core.Scope) core.Node {
					list := trips.Get()
					isLoading := loading.Get()
					msg := errMsg.Get()
					if isLoading && len(list) == 0 {
						return tripRecordSkeletons()
					}
					if msg != "" && len(list) == 0 {
						return errorCard(msg, fetchMore)
					}
					if len(list) == 0 {
						return emptyCard("暂无行程记录")
					}

					cards := make([]core.Node, 0, len(list)+2)
					for _, tr := range list {
						item := tr
						var endPtr *int64
						if item.HasEnd {
							e := item.EndMs
							endPtr = &e
						}
						start := item.StartMs
						timeRange := fmtTimeRangeMs(&start, endPtr, " 至 ")
						startAddr := item.StartAddress
						if startAddr == "" {
							startAddr = "暂无起点地址"
						}
						endAddr := item.EndAddress
						if endAddr == "" {
							endAddr = "暂无终点地址"
						}
						cards = append(cards, core.View{
							Role:    core.RoleButton,
							Label:   "查看行程统计 " + timeRange,
							OnPress: func(core.PressEvent) { app.Push(Route{Name: RouteTripStatistics, ID: item.ID}) },
							Style: core.Style{
								Background:   colCard,
								CornerRadius: 12,
								BorderCurve:  core.BorderCurveContinuous,
								Shadows:      shadowCard,
								Padding:      core.Symmetric(12, 15),
								Gap:          9,
								Active:       &core.Style{Opacity: core.Alpha(0.75)},
							},
							Children: []core.Node{
								// Header row
								core.HStack(
									core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifySpaceBetween, Gap: 8},
									core.VStack(
										core.Style{FlexGrow: 1, Gap: 2},
										core.Text{Content: timeRange, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										core.Text{
											Content: fmtOptFloat(item.AvgSpeedKm, 0, "km/h") + " · " + fmtOptFloat(item.DurationMin, 0, "分钟"),
											Style:   core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted},
										},
									),
									core.View{
										Style: core.Style{Background: colBlue, CornerRadius: 999, Padding: core.Symmetric(4, 11)},
										Children: []core.Node{
											core.Text{Content: fmtOptFloat(item.DistanceKm, 1, " km"), Style: core.Style{FontSize: 13, FontVariant: core.FontTabularNums, Color: colCard}},
										},
									},
								),
								hDivider(),
								// Route row with start.svg, beacon.svg, end.svg
								core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 10, Padding: core.Symmetric(2, 0)},
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/start.svg", 11, 11),
											core.Text{Content: "起点", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.Text{Content: startAddr, Style: core.Style{FontSize: 12, Color: colText}},
									),
									svgIcon("trip/record/beacon.svg", 14, 14),
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/end.svg", 11, 11),
											core.Text{Content: "终点", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.Text{Content: endAddr, Style: core.Style{FontSize: 12, Color: colText}},
									),
								),
								hDivider(),
								// Metrics row with battery.svg, range.svg, consumption.svg, arrow.svg
								core.HStack(
									core.Style{Gap: 8},
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/battery.svg", 13, 8),
											core.Text{Content: "电量", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap},
											core.Text{Content: fmtOptFloat(item.BatteryStart, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
											svgIcon("trip/record/arrow.svg", 12, 12),
											core.Text{Content: fmtOptFloat(item.BatteryEnd, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										),
									),
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/range.svg", 12, 12),
											core.Text{Content: "续航", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap},
											core.Text{Content: fmtOptFloat(item.RangeStartKm, 0, ""), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
											svgIcon("trip/record/arrow.svg", 12, 12),
											core.Text{Content: fmtOptFloat(item.RangeEndKm, 0, " km"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										),
									),
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/consumption.svg", 12, 12),
											core.Text{Content: "能耗", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.Text{Content: fmtOptFloat(item.Efficiency, 1, " Wh/km"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
									),
								),
							},
						})
					}

					if msg != "" {
						cards = append(cards, errorCard(msg, fetchMore))
					} else if !finished.Get() {
						cards = append(cards, ui.Button{
							Variant:  ui.ButtonSecondary,
							Disabled: loading.Get,
							TextFunc: func() string {
								if loading.Get() {
									return "正在加载更多…"
								}
								return "加载更多行程"
							},
							OnPress: fetchMore,
						})
					} else {
						cards = append(cards, core.VStack(
							core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 0)},
							core.Text{Content: "没有更多记录了", Style: core.Style{FontSize: 12, Color: colMuted}},
						))
					}
					return core.VStack(core.Style{Gap: 9}, cards...)
				}),
			),
		},
	}
}
