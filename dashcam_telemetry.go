package main

import (
	"fmt"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/dashcam"
)

type telemetryState struct {
	Status  dashcam.TelemetryStatus
	Sample  *dashcam.TeslaTelemetry
	Meta    *dashcam.VideoMetadata
	ErrText string
}

type dashcamTelemetryProps struct {
	Dir     func() *core.Directory
	Clip    func() *dashcam.Clip
	TimeSec func() float64
	SeekGen func() uint64
}

func DashcamTelemetryCard(cx *core.Scope, props dashcamTelemetryProps) core.Node {
	state := core.NewSignal(cx, telemetryState{Status: dashcam.TelemetryNotFound})
	expanded := core.NewSignal(cx, true)

	var mu sync.Mutex
	var openFile io.Closer
	var reader *dashcam.TelemetryReader
	var gen atomic.Uint64
	var lastBucket atomic.Int64
	lastBucket.Store(-1)

	closeOpen := func() {
		mu.Lock()
		f := openFile
		openFile = nil
		reader = nil
		mu.Unlock()
		if f != nil {
			_ = f.Close()
		}
	}
	cx.Cleanup(closeOpen)

	// Load MP4 index off the engine goroutine whenever clip changes.
	cx.Effect(func() {
		dir := props.Dir()
		clip := props.Clip()
		curGen := gen.Add(1)
		lastBucket.Store(-1)
		closeOpen()

		if dir == nil || clip == nil {
			state.Set(telemetryState{Status: dashcam.TelemetryNotFound})
			return
		}
		primary := clip.PrimaryVideo()
		if primary == nil {
			state.Set(telemetryState{Status: dashcam.TelemetryNotFound})
			return
		}

		d := *dir
		relPath := primary.Entry.Path
		entrySize := primary.Entry.Size
		state.Set(telemetryState{Status: dashcam.TelemetryLimited, ErrText: "正在索引遥测轨道…"})

		go func() {
			f, err := d.Open(relPath)
			if err != nil {
				cx.Post(func() {
					if gen.Load() == curGen {
						state.Set(telemetryState{Status: dashcam.TelemetryError, ErrText: err.Error()})
					}
				})
				return
			}
			size := entrySize
			if size <= 0 {
				if info, serr := f.Stat(); serr == nil {
					size = info.Size()
				}
			}
			var rr dashcam.RangeReader
			if ra, ok := f.(io.ReaderAt); ok {
				rr = dashcam.RangeReaderFromReaderAt(ra)
			} else if rs, ok := f.(io.ReadSeeker); ok {
				rr = dashcam.RangeReaderFromReadSeeker(rs)
			} else {
				_ = f.Close()
				cx.Post(func() {
					if gen.Load() == curGen {
						state.Set(telemetryState{Status: dashcam.TelemetryUnsupported, ErrText: "当前平台目录句柄不支持随机读取"})
					}
				})
				return
			}

			tr, err := dashcam.NewTelemetryReader(rr, size)
			if err != nil {
				_ = f.Close()
				cx.Post(func() {
					if gen.Load() == curGen {
						state.Set(telemetryState{Status: dashcam.TelemetryError, ErrText: err.Error()})
					}
				})
				return
			}
			if gen.Load() != curGen {
				_ = f.Close()
				return
			}
			mu.Lock()
			openFile = f
			reader = tr
			mu.Unlock()

			initial := tr.ReadAt(0)
			metaCopy := tr.Metadata
			cx.Post(func() {
				if gen.Load() == curGen {
					state.Set(telemetryState{
						Status:  initial.Status,
						Sample:  initial.Telemetry,
						Meta:    &metaCopy,
						ErrText: initial.Error,
					})
				}
			})
		}()
	})

	// Read SEI sample at ~10Hz buckets as playback advances or seeks.
	cx.Effect(func() {
		sec := props.TimeSec()
		_ = props.SeekGen()
		bucket := int64(math.Floor(sec * 10))
		if bucket == lastBucket.Load() {
			return
		}
		lastBucket.Store(bucket)
		curGen := gen.Load()

		go func() {
			mu.Lock()
			tr := reader
			mu.Unlock()
			if tr == nil || gen.Load() != curGen {
				return
			}
			res := tr.ReadAt(sec)
			cx.Post(func() {
				if gen.Load() == curGen {
					state.Update(func(prev telemetryState) telemetryState {
						prev.Status = res.Status
						prev.Sample = res.Telemetry
						prev.ErrText = res.Error
						return prev
					})
				}
			})
		}()
	})

	gearText := func(t *dashcam.TeslaTelemetry) string {
		if t == nil {
			return "P"
		}
		names := []string{"P", "D", "R", "N"}
		if t.Gear >= 0 && int(t.Gear) < len(names) {
			return names[t.Gear]
		}
		return "?"
	}

	apText := func(t *dashcam.TeslaTelemetry) string {
		if t == nil {
			return ""
		}
		switch t.AutopilotState {
		case 1:
			return "FSD"
		case 2:
			return "AP"
		default:
			return ""
		}
	}

	clockText := func() string {
		c := props.Clip()
		if c == nil || c.Date == "" || len(c.Time) != 8 {
			return "—"
		}
		base, err := time.Parse("2006-01-02 15:04:05", c.Date+" "+c.Time)
		if err != nil {
			return c.Date + " " + c.Time
		}
		return base.Add(time.Duration(math.Floor(props.TimeSec())) * time.Second).Format("2006/01/02 15:04:05")
	}

	return core.Show{
		When: func() bool { return props.Clip() != nil },
		Then: func(*core.Scope) core.Node {
			return core.VStack(
				core.Style{
					Padding:      core.Symmetric(12, 14),
					CornerRadius: 14,
					BorderCurve:  core.BorderCurveContinuous,
					Background:   core.RGB(0x4c4b4e),
					BorderWidth:  1,
					BorderColor:  core.RGB(0x5c5b5e),
					Shadows:      shadowPill,
					Gap:          10,
				},
				// Top row: timestamp + turn signals + AP/FSD pill + Gear pill
				core.HStack(
					core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
					core.Text{
						ContentFunc: clockText,
						Style:       core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: core.RGB(0xe0e0e3)},
					},
					core.Dynamic(func(*core.Scope) core.Node {
						s := state.Get().Sample
						leftCol := core.RGB(0x89888d)
						rightCol := core.RGB(0x89888d)
						if s != nil && s.BlinkerLeft {
							leftCol = core.RGB(0x61d584)
						}
						if s != nil && s.BlinkerRight {
							rightCol = core.RGB(0x61d584)
						}
						g := gearText(s)
						gearBg := core.RGB(0x6e6d71)
						if g == "D" {
							gearBg = core.RGB(0x36a95b)
						}
						nodes := []core.Node{
							core.Icon{SVG: inlineTurnLeftSVG, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: leftCol}},
							core.Icon{SVG: inlineTurnRightSVG, Style: core.Style{Width: core.Pt(15), Height: core.Pt(15), Color: rightCol}},
						}
						if ap := apText(s); ap != "" {
							nodes = append(nodes, core.View{
								Style: core.Style{Background: core.RGB(0x168ee6), CornerRadius: 999, Padding: core.Symmetric(2, 7)},
								Children: []core.Node{
									core.Text{Content: ap, Style: core.Style{FontSize: 10, FontWeight: core.FontWeightMedium, Color: colCard}},
								},
							})
						}
						nodes = append(nodes, core.View{
							Style: core.Style{MinWidth: core.Pt(20), AlignItems: core.AlignCenter, Background: gearBg, CornerRadius: 999, Padding: core.Symmetric(2, 6)},
							Children: []core.Node{
								core.Text{Content: g, Style: core.Style{FontSize: 10, FontWeight: core.FontWeightSemibold, Color: colCard}},
							},
						})
						return core.HStack(core.Style{AlignItems: core.AlignCenter, Gap: 6}, nodes...)
					}),
				),

				// Main row: Speed (km/h) + Brake + Pedal % + Rotating Steering Wheel + G-Force Gauge
				core.HStack(
					core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 10, Padding: core.Symmetric(4, 0)},
					core.HStack(
						core.Style{AlignItems: core.AlignBaseline, Gap: 4},
						core.Text{
							ContentFunc: func() string {
								s := state.Get().Sample
								if s == nil {
									return "0"
								}
								return fmt.Sprintf("%.0f", float64(s.SpeedMps)*3.6)
							},
							Style: core.Style{FontSize: 28, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums, Color: core.RGB(0xf8f8fa)},
						},
						core.Text{Content: "km/h", Style: core.Style{FontSize: 15, Color: core.RGB(0xe5e5ea)}},
					),
					core.Dynamic(func(*core.Scope) core.Node {
						s := state.Get().Sample
						pedal := float32(0)
						steering := float32(0)
						brakeOn := false
						if s != nil {
							pedal = s.AcceleratorPedalPosition
							steering = s.SteeringWheelAngle
							brakeOn = s.BrakeApplied || (s.SpeedMps == 0 && pedal == 0)
						}
						brakeCol := core.RGB(0x9c9ba1)
						if brakeOn {
							brakeCol = core.RGB(0xed5b56)
						}
						pedalBg := core.RGB(0x828185)
						if pedal > 0 {
							pedalBg = core.RGB(0x168ee6)
						}
						wheelCol := core.RGB(0xbab9bf)
						if s != nil {
							wheelCol = colCard
						}
						return core.HStack(
							core.Style{AlignItems: core.AlignCenter, Gap: 10},
							// Brake indicator
							core.Icon{SVG: inlineBrakeSVG, Style: core.Style{Width: core.Pt(26), Height: core.Pt(26), Color: brakeCol}},
							// Pedal disc
							core.View{
								Style: core.Style{
									Width:          core.Pt(30),
									Height:         core.Pt(30),
									CornerRadius:   15,
									Background:     pedalBg,
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifyCenter,
								},
								Children: []core.Node{
									core.Text{
										Content: fmt.Sprintf("%.0f%%", pedal),
										Style:   core.Style{FontSize: 10, FontWeight: core.FontWeightSemibold, FontVariant: core.FontTabularNums, Color: colCard},
									},
								},
							},
							// Rotating Tesla steering wheel
							core.View{
								Style: core.Style{
									Width:     core.Pt(30),
									Height:    core.Pt(30),
									Transform: core.Transform{Rotate: steering},
								},
								Children: []core.Node{
									core.Icon{SVG: inlineSteeringWheelSVG, Style: core.Style{Width: core.Pt(30), Height: core.Pt(30), Color: wheelCol}},
								},
							},
							// G-force X/Y vector gauge with arrowhead
							core.Canvas{
								Style: core.Style{Width: core.Pt(38), Height: core.Pt(38)},
								Draw: func(d *core.Drawing, size core.Size) {
									cxPt := float32(size.Width) / 2
									cyPt := float32(size.Height) / 2
									r := min(cxPt, cyPt) - 2
									d.SetStrokeColor(core.RGB(0x8b8b90)).SetLineWidth(0.9)
									d.BeginPath().Arc(cxPt, cyPt, r, 0, 2*math.Pi, false).Stroke()
									d.BeginPath().MoveTo(cxPt-r, cyPt).LineTo(cxPt+r, cyPt).MoveTo(cxPt, cyPt-r).LineTo(cxPt, cyPt+r).Stroke()

									if s == nil {
										return
									}
									mag := math.Hypot(s.AccelerationX, s.AccelerationY)
									if mag <= 0.01 {
										d.SetFillColor(core.RGB(0x279eff))
										d.BeginPath().Arc(cxPt, cyPt, 2, 0, 2*math.Pi, false).Fill()
										return
									}
									scale := float64(r) / math.Max(5, mag)
									vx := cxPt + float32(s.AccelerationX*scale)
									vy := cyPt - float32(s.AccelerationY*scale)
									ang := math.Atan2(float64(vy-cyPt), float64(vx-cxPt))
									d.SetStrokeColor(core.RGB(0x279eff)).SetLineWidth(1.8)
									d.BeginPath().MoveTo(cxPt, cyPt).LineTo(vx, vy).Stroke()
									// Arrowhead wings
									headLen := 4.5
									ax1 := vx - float32(headLen*math.Cos(ang-0.55))
									ay1 := vy - float32(headLen*math.Sin(ang-0.55))
									ax2 := vx - float32(headLen*math.Cos(ang+0.55))
									ay2 := vy - float32(headLen*math.Sin(ang+0.55))
									d.BeginPath().MoveTo(ax1, ay1).LineTo(vx, vy).LineTo(ax2, ay2).Stroke()
								},
							},
						)
					}),
				),

				// Bottom divider + metadata & expand toggle
				core.View{Style: core.Style{Height: core.Pt(1), Background: core.RGB(0x5c5b5e)}},
				core.HStack(
					core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
					core.Text{
						ContentFunc: func() string {
							st := state.Get()
							if st.ErrText != "" {
								return st.ErrText
							}
							if st.Meta != nil {
								return fmt.Sprintf("%dx%d · %s · %d 帧", st.Meta.Width, st.Meta.Height, st.Meta.Codec, st.Meta.TotalSamples)
							}
							return "等待遥测数据"
						},
						Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: core.RGB(0xd0d0d5), FlexGrow: 1},
					},
					core.View{
						Role:    core.RoleButton,
						Label:   "展开或收起详细遥测数据",
						OnPress: func(core.PressEvent) { expanded.Set(!expanded.GetUntracked()) },
						Style:   core.Style{Padding: core.Symmetric(4, 6), Active: &core.Style{Opacity: core.Alpha(0.7)}},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if expanded.Get() {
										return "收起详细数据 ▾"
									}
									return "展开详细数据 ▸"
								},
								Style: core.Style{FontSize: 11, Color: core.RGB(0xd8d8dc)},
							},
						},
					},
				),
				core.Show{
					When: expanded.Get,
					Then: func(*core.Scope) core.Node {
						return core.Text{
							ContentFunc: func() string {
								s := state.Get().Sample
								if s == nil {
									return "当前位置无 Tesla SEI 遥测样本"
								}
								return fmt.Sprintf(
									"挡位 %s · 车速 %.1f km/h · 油门 %.1f%% · 方向盘 %.1f°\nAx %.2f · Ay %.2f · Az %.2f m/s² · 航向 %.1f° · 位置 %.5f, %.5f",
									gearText(s), float64(s.SpeedMps)*3.6, s.AcceleratorPedalPosition, s.SteeringWheelAngle,
									s.AccelerationX, s.AccelerationY, s.AccelerationZ, s.Heading, s.Latitude, s.Longitude,
								)
							},
							Style: core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: core.RGB(0xdedee2)},
						}
					},
				},
			)
		},
	}
}
