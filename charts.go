package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/teslamate"
)

type chartSeriesSpec struct {
	Label   string
	Unit    string
	Color   core.Color
	Radius  float32
	Fixed0  bool
	MaxCap  float64 // >0 enforces a fixed upper bound (e.g. 100 for battery %)
	Extract func(idx int) *float64
}

func formatClockHMS(ms int64, withSeconds bool) string {
	t := time.UnixMilli(ms).Local()
	if withSeconds {
		return t.Format("15:04:05")
	}
	return t.Format("15:04")
}

func interactiveLineChart(
	cx *core.Scope,
	title string,
	scaleNote string,
	plotHeight core.Points,
	times []int64,
	specs []chartSeriesSpec,
	withTooltipSeconds bool,
) core.Node {
	selectedIdx := core.NewSignal(cx, -1)
	plotWidth := core.NewSignal[core.Points](cx, 320)

	const inset = float32(8)

	hasValues := false
	for _, sp := range specs {
		for i := range times {
			if v := sp.Extract(i); v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
				hasValues = true
				break
			}
		}
		if hasValues {
			break
		}
	}

	var firstTime, lastTime int64
	if len(times) > 0 {
		firstTime = times[0]
		lastTime = times[len(times)-1]
	}

	xAt := func(ts int64, w float32) float32 {
		pw := float32(math.Max(0, float64(w-inset*2)))
		dur := lastTime - firstTime
		if dur <= 0 {
			return w / 2
		}
		return inset + float32(float64(ts-firstTime)/float64(dur))*pw
	}

	selectAtX := func(x core.Points) {
		if !hasValues || len(times) == 0 {
			return
		}
		w := float64(plotWidth.GetUntracked())
		pw := math.Max(1, w-float64(inset*2))
		frac := math.Max(0, math.Min(1, (float64(x)-float64(inset))/pw))
		target := firstTime + int64(frac*float64(lastTime-firstTime))
		lo, hi := 0, len(times)-1
		for lo < hi {
			mid := (lo + hi) / 2
			if times[mid] < target {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo > 0 && target-times[lo-1] <= times[lo]-target {
			lo--
		}
		selectedIdx.Set(lo)
	}

	// Build legend row.
	legendNodes := make([]core.Node, 0, len(specs))
	for _, sp := range specs {
		label := sp.Label
		if sp.Unit != "" {
			label = fmt.Sprintf("%s %s", sp.Label, sp.Unit)
		}
		legendNodes = append(legendNodes, core.HStack(
			core.Style{AlignItems: core.AlignCenter, Gap: 5},
			core.View{Style: core.Style{Width: core.Pt(6), Height: core.Pt(6), CornerRadius: 3, Background: sp.Color}},
			core.Text{Content: label, Style: core.Style{FontSize: 11, Color: core.RGB(0x485365)}},
		))
	}

	return core.VStack(
		core.Style{Gap: 6},
		core.HStack(core.Style{Gap: 14, Wrap: core.Wrap, Padding: core.Symmetric(0, 4)}, legendNodes...),
		core.View{
			Label: title,
			OnLayout: func(b core.Bounds) {
				if b.Size.Width > 0 {
					plotWidth.Set(b.Size.Width)
				}
			},
			OnMouseMove: func(e core.MouseEvent) {
				selectAtX(e.Position.X)
			},
			OnMouseLeave: func(core.MouseEvent) {
				selectedIdx.Set(-1)
			},
			OnTouch: func(e core.TouchEvent) {
				if e.Phase == core.TouchCancel {
					selectedIdx.Set(-1)
					return
				}
				if len(e.Touches) > 0 {
					selectAtX(e.Touches[0].Position.X)
				}
			},
			Style: core.Style{
				Height:       core.Pt(plotHeight),
				Background:   colCard,
				CornerRadius: 6,
				Overflow:     core.Hidden,
			},
			Children: []core.Node{
				core.Dynamic(func(*core.Scope) core.Node {
					if !hasValues {
						msg := "暂无数据曲线"
						if len(times) > 0 {
							msg = "暂无有效采样值"
						}
						return core.VStack(
							core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
							core.Text{Content: msg, Style: core.Style{FontSize: 12, Color: colMuted}},
						)
					}
					sel := selectedIdx.Get()
					return core.Canvas{
						Style: core.Style{FlexGrow: 1, Width: core.Pct(100), Height: core.Pct(100)},
						Draw: func(d *core.Drawing, size core.Size) {
							w := float32(size.Width)
							h := float32(size.Height)
							if w <= inset*2 || h <= inset*2 {
								return
							}
							// Dashed grid lines.
							d.Save()
							d.SetStrokeColor(core.RGB(0xe9edf2)).SetLineWidth(1).SetLineDash(3, 4)
							d.BeginPath()
							for _, frac := range []float32{0, 0.25, 0.5, 0.75, 1} {
								y := inset + frac*(h-inset*2)
								d.MoveTo(inset, y).LineTo(w-inset, y)
								x := inset + frac*(w-inset*2)
								d.MoveTo(x, inset).LineTo(x, h-inset)
							}
							d.Stroke()
							d.Restore()

							// Draw each series independently scaled.
							for _, sp := range specs {
								minV := math.Inf(1)
								maxV := math.Inf(-1)
								if sp.Fixed0 {
									minV = 0
									maxV = 0
								}
								if sp.MaxCap > 0 {
									minV = 0
									maxV = sp.MaxCap
								} else {
									for i := range times {
										v := sp.Extract(i)
										if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
											continue
										}
										if *v < minV {
											minV = *v
										}
										if *v > maxV {
											maxV = *v
										}
									}
									if sp.Fixed0 && minV == maxV {
										maxV = 1
									}
								}

								yAtVal := func(val float64) float32 {
									frac := 0.5
									if maxV != minV {
										frac = (val - minV) / (maxV - minV)
									}
									return h - inset - float32(frac)*(h-inset*2)
								}

								d.SetStrokeColor(sp.Color).SetLineWidth(1.8)
								d.BeginPath()
								inSegment := false
								for i, ts := range times {
									v := sp.Extract(i)
									if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
										inSegment = false
										continue
									}
									px := xAt(ts, w)
									py := yAtVal(*v)
									if !inSegment {
										d.MoveTo(px, py)
										inSegment = true
									} else {
										d.LineTo(px, py)
									}
								}
								d.Stroke()

								if sel >= 0 && sel < len(times) {
									if v := sp.Extract(sel); v != nil && !math.IsNaN(*v) {
										px := xAt(times[sel], w)
										py := yAtVal(*v)
										d.SetFillColor(sp.Color)
										d.BeginPath().Arc(px, py, sp.Radius, 0, 2*math.Pi, false).Fill()
									}
								}
							}

							// Selection vertical guide line.
							if sel >= 0 && sel < len(times) {
								sx := xAt(times[sel], w)
								d.Save()
								d.SetStrokeColor(core.RGB(0xa6afbc)).SetLineWidth(1).SetLineDash(3, 3)
								d.BeginPath().MoveTo(sx, inset).LineTo(sx, h-inset).Stroke()
								d.Restore()
							}
						},
					}
				}),
				// Floating tooltip when a point is selected.
				core.Dynamic(func(*core.Scope) core.Node {
					sel := selectedIdx.Get()
					if !hasValues || sel < 0 || sel >= len(times) {
						return core.Group{}
					}
					w := plotWidth.Get()
					tw := core.Points(164)
					if w-12 < tw {
						tw = max(core.Points(100), w-12)
					}
					sx := core.Points(xAt(times[sel], float32(w)))
					left := sx - tw/2
					if left < 6 {
						left = 6
					}
					if left > w-tw-6 {
						left = max(6, w-tw-6)
					}
					rows := make([]core.Node, 0, len(specs)+1)
					rows = append(rows, core.Text{
						Content: formatClockHMS(times[sel], withTooltipSeconds),
						Style:   core.Style{FontSize: 11, FontWeight: core.FontWeightSemibold, Color: core.RGB(0x293647)},
					})
					for _, sp := range specs {
						valStr := "—"
						if v := sp.Extract(sel); v != nil && !math.IsNaN(*v) {
							valStr = fmt.Sprintf("%.2f %s", *v, sp.Unit)
						}
						rows = append(rows, core.HStack(
							core.Style{JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter, Gap: 6},
							core.HStack(
								core.Style{AlignItems: core.AlignCenter, Gap: 4},
								core.View{Style: core.Style{Width: core.Pt(5), Height: core.Pt(5), CornerRadius: 2.5, Background: sp.Color}},
								core.Text{Content: sp.Label, Style: core.Style{FontSize: 11, Color: core.RGB(0x485365)}},
							),
							core.Text{Content: valStr, Style: core.Style{FontSize: 11, Color: colTextDark}},
						))
					}
					v := core.VStack(
						core.Style{
							Position:     core.Absolute,
							Top:          core.Pt(6),
							Left:         core.Pt(left),
							Width:        core.Pt(tw),
							Padding:      core.Symmetric(6, 8),
							CornerRadius: 7,
							Background:   core.RGBA(0xffffff, 0.95),
							BorderWidth:  1,
							BorderColor:  core.RGB(0xe9edf2),
							Gap:          2,
						},
						rows...,
					)
					v.PointerEvents = core.PointerEventsNone
					return v
				}),
			},
		},
		// X-axis start/end labels + scale note.
		core.Show{
			When: func() bool { return len(times) > 0 },
			Then: func(*core.Scope) core.Node {
				endLabel := ""
				if lastTime != firstTime {
					endLabel = formatClockHMS(lastTime, withTooltipSeconds)
				}
				return core.HStack(
					core.Style{JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(0, 6)},
					core.Text{Content: formatClockHMS(firstTime, withTooltipSeconds), Style: core.Style{FontSize: 10, Color: colMuted}},
					core.Text{Content: endLabel, Style: core.Style{FontSize: 10, Color: colMuted}},
				)
			},
		},
		core.HStack(
			core.Style{JustifyContent: core.JustifyEnd, Padding: core.Symmetric(0, 6)},
			core.Text{Content: scaleNote, Style: core.Style{FontSize: 10, Color: colMuted}},
		),
	)
}

// TripDataChart renders the interactive Speed/Power/Battery curve for TripStatisticsView.
func TripDataChart(cx *core.Scope, points []teslamate.TripCurvePoint) core.Node {
	times := make([]int64, len(points))
	for i, p := range points {
		times[i] = p.TimeMs
	}
	specs := []chartSeriesSpec{
		{Label: "速度", Unit: "km/h", Color: core.RGB(0x2489fb), Radius: 4.0, Extract: func(i int) *float64 { return points[i].Speed }},
		{Label: "功率", Unit: "kW", Color: core.RGB(0xfba124), Radius: 3.2, Extract: func(i int) *float64 { return points[i].Power }},
		{Label: "电量", Unit: "%", Color: core.RGB(0x22c960), Radius: 2.5, Extract: func(i int) *float64 { return points[i].Battery }},
	}
	return interactiveLineChart(cx, "行程数据曲线", "各指标独立刻度 · 滑动或悬停查看采样点", 130, times, specs, true)
}

// ChargeDataChart renders the interactive Power/Battery curve for ChargeDetailsView.
func ChargeDataChart(cx *core.Scope, points []teslamate.ChargeCurvePoint) core.Node {
	times := make([]int64, len(points))
	for i, p := range points {
		times[i] = p.TimeMs
	}
	specs := []chartSeriesSpec{
		{Label: "充电功率", Unit: "kW", Color: core.RGB(0x2489fb), Radius: 3.5, Fixed0: true, Extract: func(i int) *float64 { return points[i].Power }},
		{Label: "百分比", Unit: "%", Color: core.RGB(0xfba124), Radius: 2.8, Fixed0: true, MaxCap: 100, Extract: func(i int) *float64 { return points[i].Battery }},
	}
	return interactiveLineChart(cx, "充电数据曲线", "功率与电量使用独立刻度 · 滑动或悬停查看采样点", 108, times, specs, false)
}
