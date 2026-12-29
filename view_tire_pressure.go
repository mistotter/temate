package main

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/teslamate"
)

var tireTips = []string{
	"定期检查胎压，至少每月一次。",
	"按照车门标牌建议保持胎压，有助于安全、操控性和续航表现。",
	"在轮胎冷却状态下检查胎压，以获得准确读数。",
	"胎压不均会影响车辆操控性，并导致轮胎不均匀磨损。",
	"胎压过低会增加能耗并减少续航里程。",
}

func TirePressureView(cx *core.Scope, app *AppState) core.Node {
	samples := core.NewSignalFunc(cx, []teslamate.TirePressureSample(nil), nil)
	loading := core.NewSignal(cx, true)
	errMsg := core.NewSignal(cx, "")

	var disposed atomic.Bool
	cx.Cleanup(func() { disposed.Store(true) })

	fetch := func() {
		loading.Set(true)
		errMsg.Set("")
		client := app.Client()
		go func() {
			data, err := client.FetchTirePressureRecords(context.Background())
			cx.Post(func() {
				if disposed.Load() {
					return
				}
				loading.Set(false)
				if err != nil {
					errMsg.Set("胎压数据加载失败，请重试")
					return
				}
				samples.Set(data)
			})
		}()
	}

	fetch()

	type wheelSpec struct {
		label string
		get   func(teslamate.TirePressureSample) *float64
	}
	wheels := []wheelSpec{
		{"左前", func(s teslamate.TirePressureSample) *float64 { return s.FrontLeft }},
		{"右前", func(s teslamate.TirePressureSample) *float64 { return s.FrontRight }},
		{"左后", func(s teslamate.TirePressureSample) *float64 { return s.RearLeft }},
		{"右后", func(s teslamate.TirePressureSample) *float64 { return s.RearRight }},
	}

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgPage,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("Temate", "胎压状态", app.Back, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(8, 16), Gap: 12},
				core.Dynamic(func(*core.Scope) core.Node {
					if loading.Get() {
						return tirePressureSkeleton()
					}
					if msg := errMsg.Get(); msg != "" {
						return errorCard(msg, fetch)
					}
					list := samples.Get()

					var timelineNodes []core.Node
					for i, sample := range list {
						var prev *teslamate.TirePressureSample
						if i+1 < len(list) {
							prev = &list[i+1]
						}
						d, tm := fmtDateTimeMs(sample.DateMs)
						stamp := "—"
						if d != "" {
							stamp = d + " " + tm
						}

						type reading struct {
							label  string
							val    string
							change string
							dir    string
							hasChg bool
						}
						var allR, changedR []reading
						hasRise, hasDrop, missingPrev := false, false, false
						for _, w := range wheels {
							cur := w.get(sample)
							var pVal *float64
							if prev != nil {
								pVal = w.get(*prev)
							}
							r := reading{label: w.label, val: fmtOptFloat(cur, 1, " bar"), change: "—", dir: "steady"}
							if cur != nil && pVal != nil {
								delta := math.Round((math.Round(*cur*10)/10-math.Round(*pVal*10)/10)*10) / 10
								if delta == 0 {
									r.change = "持平"
								} else if delta > 0 {
									r.change = fmt.Sprintf("↑ %.1f", delta)
									r.dir = "up"
									r.hasChg = true
									hasRise = true
								} else {
									r.change = fmt.Sprintf("↓ %.1f", -delta)
									r.dir = "down"
									r.hasChg = true
									hasDrop = true
								}
							} else if prev != nil {
								missingPrev = true
							}
							allR = append(allR, r)
							if r.hasChg {
								changedR = append(changedR, r)
							}
						}
						displayR := allR
						if len(changedR) > 0 {
							displayR = changedR
						}
						note := ""
						switch {
						case prev == nil:
							note = "无更早采样可对比"
						case hasRise && hasDrop:
							note = "较上次采样有升有降"
						case missingPrev:
							note = "部分数据缺失，无法完整对比"
						case len(changedR) == 0:
							note = "较上次采样无变化"
						}

						dotCol := core.RGB(0xb5bbc4)
						boxBg := core.RGB(0xf8f9fb)
						boxBorder := core.RGB(0xe4e7ec)
						if hasDrop && !hasRise {
							dotCol = core.RGB(0xff9500)
							boxBg = core.RGB(0xfffaf3)
							boxBorder = core.RGB(0xffd8a0)
						} else if hasRise {
							dotCol = colBlue
							boxBg = core.RGB(0xf4f9ff)
							boxBorder = core.RGB(0xa1ceff)
						}

						var rowNodes []core.Node
						if note != "" {
							rowNodes = append(rowNodes, core.Text{Content: note, Style: core.Style{FontSize: 10, Color: colMuted}})
						}
						for _, rd := range displayR {
							pillBg := core.RGB(0xe9edf2)
							pillFg := core.RGB(0x777e89)
							if rd.dir == "up" {
								pillBg = core.RGB(0xddedff)
								pillFg = colBlue
							} else if rd.dir == "down" {
								pillBg = core.RGB(0xffedd5)
								pillFg = core.RGB(0xe78200)
							}
							rowNodes = append(rowNodes, core.HStack(
								core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
								core.Text{Content: rd.label, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: colMuted}},
								core.Text{Content: rd.val, Style: core.Style{FontSize: 13, FontVariant: core.FontTabularNums, Color: colText}},
								core.View{
									Style: core.Style{MinWidth: core.Pt(46), AlignItems: core.AlignCenter, Background: pillBg, CornerRadius: 4, Padding: core.Symmetric(2, 6)},
									Children: []core.Node{
										core.Text{Content: rd.change, Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: pillFg}},
									},
								},
							))
						}

						// Timeline node with colored ring marker and vertical rail
						timelineNodes = append(timelineNodes, core.VStack(
							core.Style{Gap: 5},
							core.Text{Content: stamp, Style: core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: colMuted}},
							core.HStack(
								core.Style{AlignItems: core.AlignStretch, Gap: 10},
								core.VStack(
									core.Style{Width: core.Pt(14), AlignItems: core.AlignCenter, Padding: core.Edges{Top: 6}},
									core.View{Style: core.Style{Width: core.Pt(11), Height: core.Pt(11), CornerRadius: 5.5, Background: colCard, BorderWidth: 2, BorderColor: dotCol}},
									core.View{Style: core.Style{FlexGrow: 1, Width: core.Pt(1.5), Background: dotCol, Opacity: core.Alpha(0.45)}},
								),
								core.VStack(
									core.Style{FlexGrow: 1, Background: boxBg, BorderWidth: 1, BorderColor: boxBorder, CornerRadius: 10, BorderCurve: core.BorderCurveContinuous, Padding: core.Symmetric(10, 12), Gap: 7},
									rowNodes...,
								),
							),
						))
					}

					var latest *teslamate.TirePressureSample
					if len(list) > 0 {
						latest = &list[0]
					}
					var curRows []core.Node
					for _, w := range wheels {
						var v *float64
						if latest != nil {
							v = w.get(*latest)
						}
						barStr := fmtOptFloat(v, 1, " bar")
						psiStr := "(— psi)"
						badgeText := "缺数据"
						badgeBg := colDivider
						badgeFg := colMuted2
						if v != nil {
							psiStr = fmt.Sprintf("(%.0f psi)", *v*14.5037738)
							badgeText = "已采样"
							badgeBg = colBlue
							badgeFg = colCard
						}
						curRows = append(curRows, core.HStack(
							core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
							core.Text{Content: w.label, Style: core.Style{FlexGrow: 1, FontSize: 14, Color: colText}},
							core.Text{Content: barStr, Style: core.Style{FontSize: 14, FontVariant: core.FontTabularNums, Color: colBlue}},
							core.Text{Content: psiStr, Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted}},
							core.View{
								Style: core.Style{Background: badgeBg, CornerRadius: 4, Padding: core.Symmetric(2, 6)},
								Children: []core.Node{
									core.Text{Content: badgeText, Style: core.Style{FontSize: 11, Color: badgeFg}},
								},
							},
						))
					}

					var tipNodes []core.Node
					for _, t := range tireTips {
						tipNodes = append(tipNodes, core.HStack(
							core.Style{AlignItems: core.AlignStart, Gap: 8},
							core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 3, Background: core.RGB(0xff9500), Margin: core.Edges{Top: 7}}},
							core.Text{Content: t, Style: core.Style{FlexGrow: 1, FontSize: 13, Color: colTextDark}},
						))
					}

					latestCaption := "暂无采样"
					if latest != nil {
						d, tm := fmtDateTimeMs(latest.DateMs)
						latestCaption = "采样时间：" + d + " " + tm
					}

					return core.VStack(
						core.Style{Gap: 12},
						whiteCard(16,
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 6},
								svgIcon("trip/tire/history.svg", 18, 18),
								core.Text{Content: "胎压变化历史", Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colText}},
							),
							core.Text{Content: "最近30天 · 最近3次行程 · 单位 bar（每次行程取第5个完整采样）", Style: core.Style{FontSize: 11, Color: colMuted}},
							func() core.Node {
								if len(timelineNodes) == 0 {
									return core.Text{Content: "暂无胎压记录", Style: core.Style{FontSize: 13, Color: colMuted}}
								}
								return core.VStack(core.Style{Gap: 12, Padding: core.Edges{Top: 4}}, timelineNodes...)
							}(),
						),
						whiteCard(16,
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
								core.HStack(
									core.Style{AlignItems: core.AlignCenter, Gap: 6},
									svgIcon("home/tyre.svg", 18, 18),
									core.Text{Content: "胎压状态", Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colText}},
								),
								core.View{
									Style: core.Style{Background: core.RGB(0xddedff), CornerRadius: 4, Padding: core.Symmetric(2, 7)},
									Children: []core.Node{
										core.Text{Content: func() string {
											if latest != nil {
												return "行程采样"
											}
											return "暂无采样"
										}(), Style: core.Style{FontSize: 11, Color: colBlue}},
									},
								},
							),
							core.Text{Content: latestCaption, Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colMuted}},
							core.VStack(core.Style{Gap: 11, Padding: core.Symmetric(6, 0)}, curRows...),
							core.Text{Content: "非实时数据，请以车内胎压提示和车门标牌为准。", Style: core.Style{FontSize: 11, Color: colMuted}},
						),
						whiteCard(16,
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 6},
								svgIcon("trip/tire/warning.svg", 18, 18),
								core.Text{Content: "胎压监测", Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colText}},
							),
							core.VStack(core.Style{Gap: 7, Padding: core.Edges{Top: 4}}, tipNodes...),
							core.Text{Content: "胎压会随温度和行驶状态变化，仅凭采样差值无法判断是否扎胎。", Style: core.Style{FontSize: 11, Color: colMuted}},
						),
					)
				}),
			),
		},
	}
}
