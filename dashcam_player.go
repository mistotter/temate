package main

import (
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/dashcam"
)

type cameraSource struct {
	Name       string
	Camera     string
	Path       string
	URI        string
	Err        string
	Duration   time.Duration
	FrameReady bool
}

type dashcamPlayerProps struct {
	Dir     func() *core.Directory
	Clip    func() *dashcam.Clip
	OnTime  func(seconds float64, playing bool, seekGen uint64)
}

var playbackRates = []float32{1, 2, 4, 8, 16, 32}

func DashcamPlayer(cx *core.Scope, props dashcamPlayerProps) core.Node {
	var slots [4]*core.Signal[cameraSource]
	var refs [4]*core.Ref
	for i := range slots {
		slots[i] = core.NewSignal(cx, cameraSource{Name: [4]string{"前方", "后方", "左侧", "右侧"}[i]})
		refs[i] = &core.Ref{}
	}

	focused := core.NewSignal(cx, -1) // -1 = 2x2 mosaic, 0..3 = single camera
	usePillars := core.NewSignal(cx, false)
	playing := core.NewSignal(cx, false)
	loading := core.NewSignal(cx, false)
	rateIdx := core.NewSignal(cx, 0)
	position := core.NewSignal(cx, 0.0)
	statusMsg := core.NewSignal(cx, "")
	var seekGen atomic.Uint64
	var loadRev atomic.Uint64

	// Pinch-zoom & pan state for focused camera view.
	panX := core.NewAnimatedValue(cx, 0)
	panY := core.NewAnimatedValue(cx, 0)
	zoomScale := core.NewAnimatedValue(cx, 1)
	resetZoom := func() {
		panX.Set(0)
		panY.Set(0)
		zoomScale.Set(1)
	}

	// Android MediaPlayer.setPlaybackParams throws uncaught IllegalArgumentException
	// on rates above hardware codec limits (NSGo gap #1), so cap native rate to 2x
	// on Android and use timer-based frame stepping for higher speeds.
	maxNativeRate := float32(8)
	if cx.Env().OS() == core.OSAndroid {
		maxNativeRate = 2
	}

	currentRate := func() float32 {
		return playbackRates[rateIdx.Get()]
	}

	isStepping := func() bool {
		return currentRate() > maxNativeRate
	}

	minDuration := func() float64 {
		var best float64
		for i := range slots {
			s := slots[i].Get()
			if s.URI == "" || s.Err != "" || s.Duration <= 0 {
				continue
			}
			sec := s.Duration.Seconds()
			if best == 0 || sec < best {
				best = sec
			}
		}
		return best
	}

	leaderIndex := func() int {
		for i := range slots {
			s := slots[i].GetUntracked()
			if s.URI != "" && s.Err == "" {
				return i
			}
		}
		return -1
	}

	seekAll := func(sec float64) {
		dur := minDuration()
		if dur > 0 {
			sec = math.Max(0, math.Min(sec, dur))
		} else {
			sec = math.Max(0, sec)
		}
		position.Set(sec)
		gen := seekGen.Add(1)
		target := time.Duration(sec * float64(time.Second))
		for i := range slots {
			s := slots[i].GetUntracked()
			if s.URI != "" && s.Err == "" {
				refs[i].Seek(target)
			}
		}
		if props.OnTime != nil {
			props.OnTime(sec, playing.GetUntracked(), gen)
		}
	}

	// Timer loop for >maxNativeRate frame-stepping preview (e.g. 16x/32x, or >2x on Android).
	var stopStepper atomic.Pointer[chan struct{}]
	stopStepLoop := func() {
		if ch := stopStepper.Swap(nil); ch != nil {
			close(*ch)
		}
	}
	cx.Cleanup(stopStepLoop)

	startStepLoop := func() {
		stopStepLoop()
		done := make(chan struct{})
		stopStepper.Store(&done)
		go func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					cx.Post(func() {
						if !playing.GetUntracked() || !isStepping() {
							stopStepLoop()
							return
						}
						dur := minDuration()
						if dur <= 0 {
							return
						}
						next := position.GetUntracked() + 0.2*float64(currentRate())
						if next >= dur-0.025 {
							next = 0
						}
						seekAll(next)
					})
				}
			}
		}()
	}

	loadClip := func(dir *core.Directory, clip *dashcam.Clip, pillars bool) {
		rev := loadRev.Add(1)
		stopStepLoop()
		playing.Set(false)
		focused.Set(-1)
		resetZoom()
		position.Set(0)
		statusMsg.Set("")

		assigned := dashcam.CameraSlots(clip, pillars)
		for i, slot := range assigned {
			cs := cameraSource{Name: slot.Name, Camera: slot.Camera}
			if slot.Video != nil {
				cs.Path = slot.Video.Entry.Path
			}
			slots[i].Set(cs)
		}
		if dir == nil || clip == nil {
			loading.Set(false)
			return
		}
		loading.Set(true)
		d := *dir
		// Resolve MediaURI off the engine goroutine (required for Android SAF directories).
		go func() {
			var resolved [4]cameraSource
			for i, slot := range assigned {
				cs := cameraSource{Name: slot.Name, Camera: slot.Camera}
				if slot.Video != nil {
					cs.Path = slot.Video.Entry.Path
					uri, err := d.MediaURI(slot.Video.Entry.Path)
					if err != nil {
						cs.Err = err.Error()
					} else {
						cs.URI = uri
					}
				}
				resolved[i] = cs
			}
			cx.Post(func() {
				if loadRev.Load() != rev {
					return
				}
				for i := range resolved {
					slots[i].Set(resolved[i])
				}
				loading.Set(false)
				if props.OnTime != nil {
					props.OnTime(0, false, seekGen.Add(1))
				}
			})
		}()
	}

	cx.Effect(func() {
		dir := props.Dir()
		clip := props.Clip()
		pillars := usePillars.Get()
		loadClip(dir, clip, pillars)
	})

	cx.Effect(func() {
		if playing.Get() && isStepping() {
			startStepLoop()
		} else {
			stopStepLoop()
		}
	})

	cameraTile := func(index int) core.Node {
		return core.View{
			StyleFunc: func() core.Style {
				f := focused.Get()
				if f >= 0 && f != index {
					return core.Style{Display: core.DisplayNone}
				}
				s := core.Style{
					FlexGrow:     1,
					FlexBasis:    core.Pt(0),
					MinWidth:     core.Pt(0),
					AspectRatio:  10.0 / 7.0,
					Background:   core.RGB(0x202329),
					Overflow:     core.Hidden,
					CornerRadius: 8,
				}
				return s
			},
			Children: []core.Node{
				core.Dynamic(func(*core.Scope) core.Node {
					src := slots[index].Get()
					if src.URI == "" || src.Err != "" {
						msg := "选择片段后显示录像"
						if src.Err != "" {
							msg = src.Err
						} else if src.Path != "" {
							msg = "正在打开录像…"
						} else if props.Clip() != nil {
							msg = "此片段缺少该视角"
						}
						return core.VStack(
							core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(8)},
							core.Text{Content: msg, Style: core.Style{FontSize: 12, Color: core.RGB(0x9ca3af)}},
						)
					}
					videoNode := core.Video{
						Ref:              refs[index],
						Source:           src.URI,
						Muted:            true,
						Repeat:           false,
						ResizeMode:       core.Contain,
						ProgressInterval: 100 * time.Millisecond,
						PausedFunc: func() bool {
							return !playing.Get() || isStepping()
						},
						RateFunc: func() float32 {
							r := currentRate()
							if r > maxNativeRate {
								return 1
							}
							return r
						},
						Style: core.Style{FlexGrow: 1, Width: core.Pct(100), Height: core.Pct(100)},
						OnLoad: func(info core.VideoInfo) {
							slots[index].Update(func(c cameraSource) cameraSource {
								c.Duration = info.Duration
								return c
							})
						},
						OnFirstFrame: func() {
							slots[index].Update(func(c cameraSource) cameraSource {
								c.FrameReady = true
								return c
							})
						},
						OnProgress: func(pos, _ time.Duration) {
							if !playing.GetUntracked() || isStepping() {
								return
							}
							if index == leaderIndex() {
								sec := pos.Seconds()
								position.Set(sec)
								if props.OnTime != nil {
									props.OnTime(sec, true, seekGen.Load())
								}
								// Drift correction across follower cameras (>200ms).
								for j := range slots {
									if j == index {
										continue
									}
									fs := slots[j].GetUntracked()
									if fs.URI != "" && fs.Err == "" && fs.Duration > 0 && pos < fs.Duration {
										// Only leader tracks live time in OnProgress; followers self-correct below.
									}
								}
							} else {
								leaderSec := position.GetUntracked()
								if math.Abs(pos.Seconds()-leaderSec) > 0.22 {
									refs[index].Seek(time.Duration(leaderSec * float64(time.Second)))
								}
							}
						},
						OnEnd: func() {
							if index == leaderIndex() && playing.GetUntracked() {
								seekAll(0)
							}
						},
						OnError: func(err error) {
							slots[index].Update(func(c cameraSource) cameraSource {
								c.Err = err.Error()
								return c
							})
							playing.Set(false)
						},
					}

					// Wrap focused video with pinch-zoom and pan transform.
					isFocused := focused.Get() == index
					if isFocused {
						return core.View{
							PanValues:  core.AnimatedXY{X: panX, Y: panY},
							PinchValue: zoomScale,
							OnPress: func(core.PressEvent) {
								resetZoom()
								focused.Set(-1)
							},
							Style: core.Style{
								FlexGrow: 1,
								Overflow: core.Hidden,
								Animated: &core.AnimatedStyle{
									TranslateX: panX,
									TranslateY: panY,
									Scale:      zoomScale,
								},
							},
							Children: []core.Node{videoNode},
						}
					}
					return core.View{
						OnPress: func(core.PressEvent) {
							resetZoom()
							focused.Set(index)
						},
						Style:    core.Style{FlexGrow: 1},
						Children: []core.Node{videoNode},
					}
				}),
				// Camera label badge in bottom-right corner.
				core.View{
					PointerEvents: core.PointerEventsNone,
					Style: core.Style{
						Position:     core.Absolute,
						Right:        core.Pt(6),
						Bottom:       core.Pt(6),
						Padding:      core.Symmetric(2, 6),
						CornerRadius: 4,
						Background:   core.RGBA(0x1a1f26, 0.7),
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string { return slots[index].Get().Name },
							Style:       core.Style{FontSize: 11, Color: core.RGB(0xffffff)},
						},
					},
				},
			},
		}
	}

	return core.VStack(
		core.Style{Gap: 8},
		// 2x2 camera mosaic (collapses to 1x1 when focused) with 16pt continuous frame.
		core.VStack(
			core.Style{
				Gap:          3,
				CornerRadius: 16,
				BorderCurve:  core.BorderCurveContinuous,
				Overflow:     core.Hidden,
				Background:   core.RGB(0xe8e9ee),
				Shadows:      shadowCard,
			},
			core.HStack(core.Style{Gap: 3}, cameraTile(0), cameraTile(1)),
			core.HStack(core.Style{Gap: 3}, cameraTile(2), cameraTile(3)),
		),
		// Playback control bar.
		core.HStack(
			core.Style{
				AlignItems:   core.AlignCenter,
				Gap:          10,
				Padding:      core.Symmetric(8, 12),
				CornerRadius: 12,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   core.RGB(0xf5f4f9),
			},
			ui.Button{
				TestID: "dashcam-play-toggle",
				TextFunc: func() string {
					if playing.Get() {
						return "暂停"
					}
					return "播放"
				},
				Disabled: func() bool { return minDuration() <= 0 || loading.Get() },
				OnPress: func() {
					if playing.GetUntracked() {
						playing.Set(false)
						return
					}
					if dur := minDuration(); dur > 0 && position.GetUntracked() >= dur-0.05 {
						seekAll(0)
					}
					playing.Set(true)
				},
			},
			core.View{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					ui.Slider{
						TestID:   "dashcam-scrubber",
						Label:    "录像进度",
						Min:      0,
						MaxFunc:  func() float64 { return math.Max(minDuration(), 0.1) },
						Value:    position.Get,
						Disabled: func() bool { return minDuration() <= 0 || loading.Get() },
						OnChange: func(v float64) {
							seekAll(v)
						},
					},
				},
			},
			core.Text{
				ContentFunc: func() string {
					dur := minDuration()
					rem := math.Max(0, dur-position.Get())
					return dashcam.FormatVideoTime(rem)
				},
				Style: core.Style{FontSize: 14, FontVariant: core.FontTabularNums, Color: colTextDark},
			},
			ui.Button{
				TestID:   "dashcam-rate",
				Variant:  ui.ButtonPrimary,
				TextFunc: func() string { return fmt.Sprintf("%.0fx", currentRate()) },
				Disabled: func() bool { return minDuration() <= 0 },
				OnPress: func() {
					next := (rateIdx.GetUntracked() + 1) % len(playbackRates)
					rateIdx.Set(next)
				},
			},
		),
		// Status row: pillar camera toggle, zoom reset, stepping notice.
		core.HStack(
			core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
			core.Text{
				ContentFunc: func() string {
					if loading.Get() {
						return "正在打开四路录像…"
					}
					if isStepping() && playing.Get() {
						return fmt.Sprintf("跳帧快进预览（%.0fx）", currentRate())
					}
					if f := focused.Get(); f >= 0 {
						return fmt.Sprintf("单路放大：%s（支持双指缩放/拖动，点击返回四路）", slots[f].Get().Name)
					}
					if msg := statusMsg.Get(); msg != "" {
						return msg
					}
					return "点击任意摄像头画面可单路放大"
				},
				Style: core.Style{FontSize: 12, Color: core.RGB(0x6b7280), FlexGrow: 1},
			},
			core.Show{
				When: func() bool { return focused.Get() >= 0 },
				Then: func(*core.Scope) core.Node {
					return ui.Button{
						Text:    "重置缩放",
						Variant: ui.ButtonSecondary,
						OnPress: resetZoom,
					}
				},
			},
			core.Show{
				When: func() bool {
					c := props.Clip()
					return c != nil && c.HasPillars()
				},
				Then: func(*core.Scope) core.Node {
					return ui.Button{
						Variant: ui.ButtonSecondary,
						TextFunc: func() string {
							if usePillars.Get() {
								return "查看侧摄像头"
							}
							return "查看柱摄像头"
						},
						OnPress: func() { usePillars.Set(!usePillars.GetUntracked()) },
					}
				},
			},
		),
	)
}
