package main

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// Shared Temate visual tokens matching the Vue/Figma light design system.
var (
	colBgPage   = core.RGB(0xf1f0f3)
	colBgHome   = core.RGB(0xf5f6fa)
	colCard     = core.RGB(0xffffff)
	colSubCard  = core.RGB(0xf5f7fa)
	colText     = core.RGB(0x030305)
	colTextDark = core.RGB(0x1f2937)
	colMuted    = core.RGB(0x8c9098)
	colMuted2   = core.RGB(0x6b7280)
	colBlue     = core.RGB(0x2489fb)
	colBlueSoft = core.RGB(0xeff6ff)
	colGreen    = core.RGB(0x22c960)
	colGreenAlt = core.RGB(0x2ecc71)
	colOrange   = core.RGB(0xff902e)
	colAmber    = core.RGB(0xf57c00)
	colAmberBg  = core.RGB(0xfff3e0)
	colRed      = core.RGB(0xb94343)
	colBorder   = core.RGB(0xebedf2)
	colDivider  = core.RGB(0xf0f1f6)

	shadowCard = []core.BoxShadow{
		{Offset: core.Point{Y: 2}, Blur: 10, Color: core.RGBA(0x1a2b43, 0.05)},
	}
	shadowMetric = []core.BoxShadow{
		{Offset: core.Point{Y: 1}, Blur: 4, Color: core.RGBA(0x232b3b, 0.09)},
	}
	shadowPill = []core.BoxShadow{
		{Offset: core.Point{Y: 3}, Blur: 10, Color: core.RGBA(0x111827, 0.14)},
	}
)

// NavHeader renders the standard 3-column Temate page navigation bar using the real back.svg icon.
func NavHeader(backLabel, title string, onBack func(), right core.Node) core.Node {
	var left core.Node = core.View{Style: core.Style{Width: core.Pt(78)}}
	if onBack != nil {
		left = core.View{
			Role:    core.RoleButton,
			Label:   "返回" + backLabel,
			TestID:  "nav-back",
			OnPress: func(core.PressEvent) { onBack() },
			Style: core.Style{
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				MinHeight:  core.Pt(44),
				MinWidth:   core.Pt(78),
				Gap:        3,
				Active:     &core.Style{Opacity: core.Alpha(0.6)},
			},
			Children: []core.Node{
				svgIcon("trip/record/back.svg", 16, 16),
				core.Text{Content: backLabel, Style: core.Style{FontSize: 14, Color: colBlue}},
			},
		}
	}
	if right == nil {
		right = core.View{Style: core.Style{Width: core.Pt(78)}}
	}
	return core.HStack(
		core.Style{
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
			MinHeight:      core.Pt(52),
			Padding:        core.Symmetric(4, 18),
			Gap:            8,
		},
		left,
		core.Text{
			TestID:  "nav-title",
			Content: title,
			Style:   core.Style{FontSize: 16, FontWeight: core.FontWeightMedium, Color: colText},
		},
		right,
	)
}

func whiteCard(pad core.Points, children ...core.Node) core.Node {
	return core.VStack(
		core.Style{
			Background:   colCard,
			CornerRadius: 13,
			BorderCurve:  core.BorderCurveContinuous,
			Shadows:      shadowCard,
			Padding:      core.All(pad),
			Gap:          8,
		},
		children...,
	)
}

func hDivider() core.Node {
	return core.View{
		Style: core.Style{
			Height:     core.Pt(1),
			Background: colDivider,
		},
	}
}

func errorCard(msg string, onRetry func()) core.Node {
	return core.VStack(
		core.Style{
			Background:   colCard,
			CornerRadius: 13,
			BorderCurve:  core.BorderCurveContinuous,
			Shadows:      shadowCard,
			Padding:      core.All(20),
			AlignItems:   core.AlignCenter,
			Gap:          12,
		},
		core.Text{Content: msg, Style: core.Style{FontSize: 14, Color: colMuted2}},
		ui.Button{Text: "重新加载", Variant: ui.ButtonSecondary, OnPress: onRetry},
	)
}

func emptyCard(msg string) core.Node {
	return core.VStack(
		core.Style{
			Background:   colCard,
			CornerRadius: 13,
			BorderCurve:  core.BorderCurveContinuous,
			Shadows:      shadowCard,
			Padding:      core.Symmetric(28, 16),
			AlignItems:   core.AlignCenter,
		},
		core.Text{Content: msg, Style: core.Style{FontSize: 14, Color: colMuted}},
	)
}

func skeletonBox(width core.Length, height, radius core.Points) core.Node {
	return core.View{
		Style: core.Style{
			Width:        width,
			Height:       core.Pt(height),
			CornerRadius: radius,
			Background:   core.RGB(0xeff0f3),
		},
	}
}

func tripRecordSkeletons() core.Node {
	cards := make([]core.Node, 0, 3)
	for range 3 {
		cards = append(cards, whiteCard(14,
			core.HStack(
				core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
				skeletonBox(core.Pct(52), 16, 4),
				skeletonBox(core.Pt(64), 26, 13),
			),
			skeletonBox(core.Pt(96), 12, 4),
			hDivider(),
			core.HStack(
				core.Style{Gap: 14, Padding: core.Symmetric(2, 0)},
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(32), 11, 4), skeletonBox(core.Pct(100), 28, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(32), 11, 4), skeletonBox(core.Pct(100), 28, 4)),
			),
			hDivider(),
			core.HStack(
				core.Style{Gap: 14},
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(32), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(32), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(32), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
			),
		))
	}
	return core.VStack(core.Style{Gap: 9}, cards...)
}

func chargeRecordSkeletons() core.Node {
	cards := make([]core.Node, 0, 4)
	for range 4 {
		cards = append(cards, whiteCard(14,
			core.HStack(
				core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifySpaceBetween, Gap: 12},
				skeletonBox(core.Pct(72), 26, 4),
				skeletonBox(core.Pt(48), 24, 12),
			),
			skeletonBox(core.Pct(64), 12, 4),
			hDivider(),
			core.HStack(
				core.Style{Gap: 14},
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(40), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(40), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(40), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
			),
		))
	}
	return core.VStack(core.Style{Gap: 9}, cards...)
}

func parkRecordSkeletons() core.Node {
	cards := make([]core.Node, 0, 4)
	for range 4 {
		cards = append(cards, whiteCard(14,
			core.HStack(
				core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12},
				skeletonBox(core.Pct(64), 16, 4),
				skeletonBox(core.Pt(78), 24, 12),
			),
			skeletonBox(core.Pct(48), 12, 4),
			hDivider(),
			core.VStack(core.Style{Gap: 6}, skeletonBox(core.Pt(58), 11, 4), skeletonBox(core.Pct(74), 15, 4)),
			hDivider(),
			core.HStack(
				core.Style{Gap: 14},
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(50), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(50), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(50), 11, 4), skeletonBox(core.Pct(100), 15, 4)),
			),
		))
	}
	return core.VStack(core.Style{Gap: 9}, cards...)
}

func tripStatisticsSkeleton() core.Node {
	var rows []core.Node
	for range 6 {
		rows = append(rows, core.HStack(
			core.Style{Gap: 8},
			core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(66), CornerRadius: 10, Background: colBgPage}},
			core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(66), CornerRadius: 10, Background: colBgPage}},
			core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(66), CornerRadius: 10, Background: colBgPage}},
		))
	}
	return core.VStack(
		core.Style{Gap: 12},
		skeletonBox(core.Pct(100), 76, 12),
		core.VStack(core.Style{Gap: 8}, rows...),
		skeletonBox(core.Pct(100), 148, 10),
	)
}

func chargeDetailsSkeleton() core.Node {
	return core.VStack(
		core.Style{Gap: 10},
		whiteCard(15,
			skeletonBox(core.Pct(66), 15, 5),
			core.HStack(
				core.Style{Gap: 24, Padding: core.Symmetric(6, 0)},
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(60), 12, 4), skeletonBox(core.Pt(92), 20, 5)),
				core.VStack(core.Style{FlexGrow: 1, Gap: 6}, skeletonBox(core.Pt(60), 12, 4), skeletonBox(core.Pt(92), 20, 5)),
			),
			skeletonBox(core.Pct(100), 118, 6),
		),
		whiteCard(15,
			skeletonBox(core.Pt(108), 18, 5),
			core.HStack(
				core.Style{Gap: 8},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
			),
			core.HStack(
				core.Style{Gap: 8},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
				core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(64), CornerRadius: 8, Background: core.RGB(0xeff0f3)}},
			),
		),
		whiteCard(15, skeletonBox(core.Pct(100), 96, 6)),
	)
}

func tirePressureSkeleton() core.Node {
	var histBlocks []core.Node
	histBlocks = append(histBlocks, skeletonBox(core.Pt(136), 18, 5))
	for range 3 {
		histBlocks = append(histBlocks,
			core.VStack(
				core.Style{Gap: 8, Padding: core.Edges{Top: 6}},
				skeletonBox(core.Pt(82), 26, 5),
				core.View{Style: core.Style{Padding: core.Edges{Left: 24}}, Children: []core.Node{skeletonBox(core.Pct(100), 86, 8)}},
			),
		)
	}
	return core.VStack(
		core.Style{Gap: 12},
		whiteCard(16, histBlocks...),
		whiteCard(16,
			skeletonBox(core.Pt(108), 18, 5),
			skeletonBox(core.Pct(100), 22, 5),
			skeletonBox(core.Pct(100), 22, 5),
			skeletonBox(core.Pct(100), 22, 5),
			skeletonBox(core.Pct(100), 22, 5),
		),
	)
}

func dashcamListSkeletons() core.Node {
	rows := make([]core.Node, 0, 5)
	for range 5 {
		rows = append(rows, skeletonBox(core.Pct(100), 34, 6))
	}
	return core.VStack(core.Style{Gap: 6}, rows...)
}

func fmtOptFloat(v *float64, digits int, suffix string) string {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return "—"
	}
	return fmt.Sprintf("%.*f%s", digits, *v, suffix)
}

func fmtDateTimeMs(ms *int64) (datePart, timePart string) {
	if ms == nil {
		return "", ""
	}
	t := time.UnixMilli(*ms).Local()
	return t.Format("2006-01-02"), t.Format("15:04")
}

func fmtTimeRangeMs(startMs, endMs *int64, sep string) string {
	sd, st := fmtDateTimeMs(startMs)
	ed, et := fmtDateTimeMs(endMs)
	left := "—"
	if sd != "" {
		left = sd + " " + st
	}
	right := "—"
	if ed != "" {
		if ed == sd {
			right = et
		} else {
			right = ed + " " + et
		}
	}
	return left + sep + right
}

func fmtDurationMinCompact(v *float64) string {
	if v == nil {
		return "—"
	}
	mins := int(math.Round(*v))
	if mins == 0 && *v > 0 {
		return "不足1分钟"
	}
	days := mins / 1440
	hours := (mins % 1440) / 60
	rem := mins % 60
	out := ""
	if days > 0 {
		out += fmt.Sprintf("%d天", days)
	}
	if hours > 0 {
		out += fmt.Sprintf("%d小时", hours)
	}
	if rem > 0 || mins == 0 {
		out += fmt.Sprintf("%d分钟", rem)
	}
	return out
}
