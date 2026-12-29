package main

import (
	"context"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

func ChargeRecordView(cx *core.Scope, app *AppState) core.Node {
	const pageSize = 20

	charges := core.NewSignalFunc(cx, []teslamate.ChargeRecordItem(nil), nil)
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
		offset := len(charges.GetUntracked())
		client := app.Client()
		go func() {
			list, err := client.FetchChargeRecords(context.Background(), offset, pageSize)
			cx.Post(func() {
				fetching.Store(false)
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("充电记录加载失败，请重试")
					return
				}
				charges.Update(func(prev []teslamate.ChargeRecordItem) []teslamate.ChargeRecordItem {
					return append(append([]teslamate.ChargeRecordItem(nil), prev...), list...)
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
			NavHeader("Temate", "充电记录", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 10},
				core.Dynamic(func(*core.Scope) core.Node {
					list := charges.Get()
					isLoading := loading.Get()
					msg := errMsg.Get()
					if isLoading && len(list) == 0 {
						return chargeRecordSkeletons()
					}
					if msg != "" && len(list) == 0 {
						return errorCard(msg, fetchMore)
					}
					if len(list) == 0 {
						return emptyCard("暂无充电记录")
					}

					cards := make([]core.Node, 0, len(list)+2)
					for _, ch := range list {
						item := ch
						loc := item.Location
						if loc == "" {
							loc = "暂无充电地址"
						}
						typeLabel := "类型未知"
						typeBg := colBlue
						if item.ChargeType == "DC" {
							typeLabel = "快充"
							typeBg = core.RGB(0x22b86b)
						} else if item.ChargeType == "AC" {
							typeLabel = "慢充"
						}
						timeRange := fmtTimeRangeMs(item.StartMs, item.EndMs, " 至 ")
						cards = append(cards, core.View{
							Role:    core.RoleButton,
							Label:   "查看充电详情 " + timeRange,
							OnPress: func(core.PressEvent) { app.Push(Route{Name: RouteChargeDetails, ID: item.ID}) },
							Style: core.Style{
								Background:   colCard,
								CornerRadius: 12,
								BorderCurve:  core.BorderCurveContinuous,
								Shadows:      shadowCard,
								Padding:      core.Symmetric(12, 15),
								Gap:          8,
								Active:       &core.Style{Opacity: core.Alpha(0.75)},
							},
							Children: []core.Node{
								core.HStack(
									core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifySpaceBetween, Gap: 10},
									core.Text{Content: loc, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: colText}},
									core.View{
										Style: core.Style{Background: typeBg, CornerRadius: 999, Padding: core.Symmetric(3, 11)},
										Children: []core.Node{
											core.Text{Content: typeLabel, Style: core.Style{FontSize: 12, Color: colCard}},
										},
									},
								),
								core.Text{Content: timeRange, Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted}},
								hDivider(),
								core.HStack(
									core.Style{Gap: 8, Padding: core.Edges{Top: 2}},
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/charge/energy_list.svg", 12, 12),
											core.Text{Content: "充电量", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.Text{Content: fmtOptFloat(item.EnergyAdded, 1, " kWh"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
									),
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/charge/duration_list.svg", 12, 12),
											core.Text{Content: "时长", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.Text{Content: fmtOptFloat(item.DurationMin, 0, " 分钟"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
									),
									core.VStack(
										core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 4},
											svgIcon("trip/record/battery.svg", 13, 8),
											core.Text{Content: "电池", Style: core.Style{FontSize: 11, Color: colMuted}},
										),
										core.HStack(
											core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap},
											core.Text{Content: fmtOptFloat(item.BatteryStart, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
											svgIcon("trip/record/arrow.svg", 12, 12),
											core.Text{Content: fmtOptFloat(item.BatteryEnd, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										),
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
								return "加载更多充电记录"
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
