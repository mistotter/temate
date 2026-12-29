package main

import (
	"context"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

func ParkRecordView(cx *core.Scope, app *AppState) core.Node {
	const pageSize = 20

	parks := core.NewSignalFunc(cx, []teslamate.ParkRecordItem(nil), nil)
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
		offset := len(parks.GetUntracked())
		client := app.Client()
		go func() {
			list, err := client.FetchParkRecords(context.Background(), offset, pageSize)
			cx.Post(func() {
				fetching.Store(false)
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("停车记录加载失败，请重试")
					return
				}
				parks.Update(func(prev []teslamate.ParkRecordItem) []teslamate.ParkRecordItem {
					return append(append([]teslamate.ParkRecordItem(nil), prev...), list...)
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
			NavHeader("Temate", "停车记录", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 10},
				core.Dynamic(func(*core.Scope) core.Node {
					list := parks.Get()
					isLoading := loading.Get()
					msg := errMsg.Get()
					if isLoading && len(list) == 0 {
						return parkRecordSkeletons()
					}
					if msg != "" && len(list) == 0 {
						return errorCard(msg, fetchMore)
					}
					if len(list) == 0 {
						return emptyCard("暂无停车记录")
					}

					cards := make([]core.Node, 0, len(list)+2)
					for _, pk := range list {
						loc := pk.Address
						if loc == "" {
							loc = "暂无停车地址"
						}

						var metaChildren []core.Node
						if pk.IsOngoing {
							metaChildren = append(metaChildren, core.Text{Content: "停车中 · ", Style: core.Style{FontSize: 11, FontWeight: core.FontWeightMedium, Color: colBlue}})
						}
						metaChildren = append(metaChildren, core.Text{
							Content: fmtDurationMinCompact(pk.DurationMin) + " · 休眠占比" + fmtOptFloat(pk.SleepRatio, 1, "%"),
							Style:   core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted},
						})

						var notes []core.Node
						if pk.SleepIncomplete {
							notes = append(notes, core.Text{Content: "状态记录不完整，休眠占比仅含已记录部分", Style: core.Style{FontSize: 10, Color: colMuted}})
						}
						if pk.IsOngoing {
							notes = append(notes, core.Text{Content: "数据截至上述结束时间的最近采样", Style: core.Style{FontSize: 10, Color: colMuted}})
						}

						children := []core.Node{
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
								core.Text{Content: fmtTimeRangeMs(pk.StartMs, pk.EndMs, " 至 "), Style: core.Style{FlexGrow: 1, FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
								core.View{
									Style: core.Style{Background: colBlue, CornerRadius: 999, Padding: core.Symmetric(4, 9)},
									Children: []core.Node{
										core.Text{Content: "功率" + fmtOptFloat(pk.PowerW, 1, " W"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colCard}},
									},
								},
							),
							core.HStack(core.Style{AlignItems: core.AlignCenter}, metaChildren...),
							hDivider(),
							core.VStack(
								core.Style{Gap: 3, Padding: core.Symmetric(2, 0)},
								core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 4},
									svgIcon("trip/park/location.svg", 12, 12),
									core.Text{Content: "停车位置", Style: core.Style{FontSize: 11, Color: colMuted}},
								),
								core.Text{Content: loc, Style: core.Style{FontSize: 12, Color: colText}},
							),
							hDivider(),
							core.HStack(
								core.Style{Gap: 8, Padding: core.Edges{Top: 2}},
								core.VStack(
									core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 4},
										svgIcon("trip/record/battery.svg", 13, 8),
										core.Text{Content: "电池变化", Style: core.Style{FontSize: 11, Color: colMuted}},
									),
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap},
										core.Text{Content: fmtOptFloat(pk.BatteryStart, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										svgIcon("trip/record/arrow.svg", 12, 12),
										core.Text{Content: fmtOptFloat(pk.BatteryEnd, 0, "%"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
									),
								),
								core.VStack(
									core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 4},
										svgIcon("trip/record/consumption.svg", 12, 12),
										core.Text{Content: "表显续航", Style: core.Style{FontSize: 11, Color: colMuted}},
									),
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 3, Wrap: core.Wrap},
										core.Text{Content: fmtOptFloat(pk.RangeStartKm, 0, ""), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
										svgIcon("trip/record/arrow.svg", 12, 12),
										core.Text{Content: fmtOptFloat(pk.RangeEndKm, 0, " km"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
									),
								),
								core.VStack(
									core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 3},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, Gap: 4},
										svgIcon("trip/charge/energy_list.svg", 12, 12),
										core.Text{Content: "消耗电量", Style: core.Style{FontSize: 11, Color: colMuted}},
									),
									core.Text{Content: fmtOptFloat(pk.ConsumptionKWh, 2, " 度"), Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText}},
								),
							),
						}
						children = append(children, notes...)
						cards = append(cards, whiteCard(14, children...))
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
								return "加载更多停车记录"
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
