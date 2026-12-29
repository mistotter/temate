package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

func TripReportView(cx *core.Scope, app *AppState) core.Node {
	now := time.Now()
	curYear := core.NewSignal(cx, now.Year())
	curMonth := core.NewSignal(cx, int(now.Month()))
	pickerYear := core.NewSignal(cx, now.Year())
	pickerMonth := core.NewSignal(cx, int(now.Month()))
	pickerOpen := core.NewSignal(cx, false)

	stats := core.NewSignal(cx, teslamate.TripReportStats{})
	days := core.NewSignalFunc(cx, []teslamate.CalendarDayDetail(nil), nil)
	loading := core.NewSignal(cx, true)
	errMsg := core.NewSignal(cx, "")

	var reqID atomic.Uint64
	var disposed atomic.Bool
	cx.Cleanup(func() { disposed.Store(true) })

	fetchReport := func(y, m int) {
		id := reqID.Add(1)
		loading.Set(true)
		errMsg.Set("")
		client := app.Client()
		go func() {
			st, cal, err := client.FetchTripReport(context.Background(), y, m)
			cx.Post(func() {
				if disposed.Load() || reqID.Load() != id {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("行程报告加载失败，请重试")
					return
				}
				stats.Set(st)
				days.Set(cal)
			})
		}()
	}

	cx.Effect(func() {
		fetchReport(curYear.Get(), curMonth.Get())
	})

	maxYear := max(2033, now.Year())
	var years []int
	for y := 2023; y <= maxYear; y++ {
		years = append(years, y)
	}
	weekDays := []string{"一", "二", "三", "四", "五", "六", "日"}

	dateBtn := core.View{
		Role:   core.RoleButton,
		TestID: "report-date-btn",
		Label:  "选择年月",
		OnPress: func(core.PressEvent) {
			pickerYear.Set(curYear.GetUntracked())
			pickerMonth.Set(curMonth.GetUntracked())
			pickerOpen.Set(true)
		},
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          6,
			Background:   colCard,
			CornerRadius: 7,
			Shadows:      shadowCard,
			Padding:      core.Symmetric(6, 9),
			Active:       &core.Style{Opacity: core.Alpha(0.7)},
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string { return fmt.Sprintf("%04d-%02d", curYear.Get(), curMonth.Get()) },
				Style:       core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText},
			},
			svgIcon("trip/report/date_piker_blue.svg", 13, 13),
		},
	}

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgPage,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("Temate", "行程报告", app.Back, dateBtn),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 12},
				core.Dynamic(func(*core.Scope) core.Node {
					if msg := errMsg.Get(); msg != "" {
						return errorCard(msg, func() { fetchReport(curYear.GetUntracked(), curMonth.GetUntracked()) })
					}
					st := stats.Get()
					calList := days.Get()
					isLoading := loading.Get()

					type kpi struct {
						label string
						val   string
						color core.Color
					}
					kpis := []kpi{
						{"行驶（次）", fmt.Sprintf("%d", st.Trips), colBlue},
						{"里程（km）", fmt.Sprintf("%.0f", st.MileageKm), colText},
						{"驾驶时间（h）", fmt.Sprintf("%.1f", st.DriveTimeHours), colText},
						{"能耗（Wh/km）", fmt.Sprintf("%.0f", st.EnergyConsumption), colText},
						{"充电（次）", fmt.Sprintf("%d", st.Charges), colText},
						{"充入（度）", fmt.Sprintf("%.1f", st.ChargedKWh), colText},
						{"总消耗（度）", fmt.Sprintf("%.2f", st.TotalConsumption), colGreen},
						{"行驶消耗（度）", fmt.Sprintf("%.2f", st.DriveConsumption), colText},
						{"停车消耗（度）", fmt.Sprintf("%.2f", st.ParkConsumption), colText},
					}

					var kpiRows []core.Node
					for rowStart := 0; rowStart < len(kpis); rowStart += 3 {
						var cols []core.Node
						for i := rowStart; i < rowStart+3 && i < len(kpis); i++ {
							k := kpis[i]
							var valNode core.Node
							if isLoading {
								valNode = skeletonBox(core.Pt(42), 18, 4)
							} else {
								valNode = core.Text{Content: k.val, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, Color: k.color}}
							}
							cols = append(cols, core.VStack(
								core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 4},
								core.Text{Content: k.label, Style: core.Style{FontSize: 11, Color: colMuted}},
								valNode,
							))
						}
						kpiRows = append(kpiRows, core.HStack(core.Style{Gap: 8}, cols...))
					}

					y, m := curYear.Get(), curMonth.Get()
					firstDay := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.Local)
					daysInMonth := time.Date(y, time.Month(m+1), 0, 0, 0, 0, 0, time.Local).Day()
					startOffset := (int(firstDay.Weekday()) + 6) % 7

					dayMap := make(map[int]teslamate.CalendarDayDetail, len(calList))
					driveDays, chargeDays := 0, 0
					for _, d := range calList {
						dayMap[d.Day] = d
						if d.HasDrive {
							driveDays++
						}
						if d.HasCharge {
							chargeDays++
						}
					}

					var cells []*teslamate.CalendarDayDetail
					for i := 0; i < startOffset; i++ {
						cells = append(cells, nil)
					}
					for d := 1; d <= daysInMonth; d++ {
						if detail, ok := dayMap[d]; ok {
							cp := detail
							cells = append(cells, &cp)
						} else {
							cells = append(cells, &teslamate.CalendarDayDetail{Day: d})
						}
					}
					for len(cells)%7 != 0 {
						cells = append(cells, nil)
					}

					var weekHeader []core.Node
					for _, wd := range weekDays {
						weekHeader = append(weekHeader, core.View{
							Style: core.Style{
								FlexGrow:       1,
								FlexBasis:      core.Pt(0),
								Height:         core.Pt(27),
								Background:     colDivider,
								CornerRadius:   6,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifyCenter,
							},
							Children: []core.Node{
								core.Text{Content: wd, Style: core.Style{FontSize: 12, Color: colMuted}},
							},
						})
					}

					var calRows []core.Node
					for r := 0; r < len(cells); r += 7 {
						var rowCells []core.Node
						for c := 0; c < 7; c++ {
							cell := cells[r+c]
							if cell == nil {
								rowCells = append(rowCells, core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(44)}})
								continue
							}
							bg := core.Color(0)
							mileageColor := colBlue
							if cell.HasDrive {
								bg = core.RGBA(0x2489fb, 0.08)
							}
							if cell.HasCharge {
								bg = core.RGBA(0x22c960, 0.08)
								mileageColor = core.RGB(0x03c54b)
							}
							var kids []core.Node
							kids = append(kids, core.Text{
								Content: fmt.Sprintf("%d", cell.Day),
								Style:   core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colText},
							})
							if cell.HasDrive {
								kids = append(kids, core.Text{
									Content: fmt.Sprintf("%.1fkm", cell.MileageKm),
									Style:   core.Style{FontSize: 9, FontVariant: core.FontTabularNums, Color: mileageColor},
								})
							}
							if cell.HasCharge {
								kids = append(kids, core.View{
									Style: core.Style{Position: core.Absolute, Top: core.Pt(2), Right: core.Pt(2)},
									Children: []core.Node{
										svgIcon("trip/report/flash.svg", 12, 12),
									},
								})
							}
							rowCells = append(rowCells, core.VStack(
								core.Style{
									FlexGrow:       1,
									FlexBasis:      core.Pt(0),
									Height:         core.Pt(44),
									Background:     bg,
									CornerRadius:   7,
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifyStart,
									Padding:        core.Edges{Top: 7, Bottom: 4},
									Gap:            3,
								},
								kids...,
							))
						}
						calRows = append(calRows, core.HStack(core.Style{Gap: 5}, rowCells...))
					}

					return core.VStack(
						core.Style{Gap: 12},
						whiteCard(16,
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 6},
								svgIcon("trip/report/statistic.svg", 22, 22),
								core.Text{Content: "数据统计", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightMedium, Color: colText}},
							),
							core.VStack(core.Style{Gap: 12, Padding: core.Edges{Top: 4}}, kpiRows...),
						),
						whiteCard(16,
							core.HStack(
								core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifySpaceBetween},
								core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 6},
									svgIcon("trip/report/date_piker_purple.svg", 18, 18),
									core.Text{Content: fmt.Sprintf("%d月行程日历", m), Style: core.Style{FontSize: 16, FontWeight: core.FontWeightMedium, Color: colText}},
								),
								core.VStack(
									core.Style{AlignItems: core.AlignStretch, Gap: 3},
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
										svgIcon("trip/report/circle_blue.svg", 5, 5),
										core.Text{Content: fmt.Sprintf("%d天有驾驶", driveDays), Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, TextAlign: core.TextAlignRight, Color: colMuted}},
									),
									core.HStack(
										core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6},
										svgIcon("trip/report/circle_green.svg", 5, 5),
										core.Text{Content: fmt.Sprintf("%d天有充电", chargeDays), Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, TextAlign: core.TextAlignRight, Color: colMuted}},
									),
								),
							),
							core.HStack(core.Style{Gap: 5, Padding: core.Edges{Top: 4}}, weekHeader...),
							core.VStack(core.Style{Gap: 6, Padding: core.Edges{Top: 6}}, calRows...),
							core.Show{
								When: func() bool { return !isLoading && driveDays == 0 && chargeDays == 0 },
								Then: func(*core.Scope) core.Node {
									return core.VStack(
										core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Top: 6}},
										core.Text{Content: "本月暂无驾驶和充电记录", Style: core.Style{FontSize: 12, Color: colMuted}},
									)
								},
							},
						),
					)
				}),

				// Year/Month Picker Dialog
				ui.Dialog{
					Open:         pickerOpen.Get,
					OnOpenChange: func(open bool, _ base.Reason) { pickerOpen.Set(open) },
					Title:        "选择年月",
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string { return fmt.Sprintf("当前选择：%d年%d月", pickerYear.Get(), pickerMonth.Get()) },
							Style:       core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, Color: colBlue},
						},
						core.Text{Content: "年份", Style: core.Style{FontSize: 12, Color: colMuted}},
						core.Dynamic(func(*core.Scope) core.Node {
							selY := pickerYear.Get()
							var btns []core.Node
							for _, y := range years {
								v := ui.ButtonSecondary
								if y == selY {
									v = ui.ButtonPrimary
								}
								yearVal := y
								btns = append(btns, ui.Button{
									Text:    fmt.Sprintf("%d", yearVal),
									Variant: v,
									OnPress: func() { pickerYear.Set(yearVal) },
								})
							}
							return core.HStack(core.Style{Wrap: core.Wrap, Gap: 6}, btns...)
						}),
						hDivider(),
						core.Text{Content: "月份", Style: core.Style{FontSize: 12, Color: colMuted}},
						core.Dynamic(func(*core.Scope) core.Node {
							selM := pickerMonth.Get()
							var btns []core.Node
							for m := 1; m <= 12; m++ {
								v := ui.ButtonSecondary
								if m == selM {
									v = ui.ButtonPrimary
								}
								monthVal := m
								btns = append(btns, ui.Button{
									Text:    fmt.Sprintf("%d月", monthVal),
									Variant: v,
									OnPress: func() { pickerMonth.Set(monthVal) },
								})
							}
							return core.HStack(core.Style{Wrap: core.Wrap, Gap: 6}, btns...)
						}),
					},
					Footer: []core.Node{
						ui.Button{Text: "取消", Variant: ui.ButtonSecondary, OnPress: func() { pickerOpen.Set(false) }},
						ui.Button{Text: "完成", OnPress: func() {
							pickerOpen.Set(false)
							curYear.Set(pickerYear.GetUntracked())
							curMonth.Set(pickerMonth.GetUntracked())
						}},
					},
				},
			),
		},
	}
}
