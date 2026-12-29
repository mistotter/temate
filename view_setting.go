package main

import (
	"context"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"temate/internal/teslamate"
)

func SettingView(cx *core.Scope, app *AppState, initMode bool) core.Node {
	cfg := app.Config.GetUntracked()
	grafanaURL := core.NewSignal(cx, cfg.GrafanaURL)
	apiKey := core.NewSignal(cx, cfg.APIKey)
	saving := core.NewSignal(cx, false)
	feedback := core.NewSignal(cx, "")
	feedbackErr := core.NewSignal(cx, false)

	loadToggle := func(key string) bool {
		v, ok := app.Storage.GetItem(key)
		if !ok {
			return true
		}
		return v != "false"
	}
	tripNotify := core.NewSignal(cx, loadToggle(storageNotifyTripKey))
	chargeNotify := core.NewSignal(cx, loadToggle(storageNotifyChargeKey))

	handleSave := func() {
		u := strings.TrimSpace(grafanaURL.GetUntracked())
		k := strings.TrimSpace(apiKey.GetUntracked())
		if u == "" || k == "" {
			feedbackErr.Set(true)
			feedback.Set("请填写完整的 Grafana URL 和 Token")
			return
		}
		saving.Set(true)
		feedbackErr.Set(false)
		feedback.Set("正在验证 Grafana 数据源…")
		go func() {
			ds, err := teslamate.FetchDefaultDatasource(context.Background(), nil, u, k)
			cx.Post(func() {
				saving.Set(false)
				if err != nil {
					feedbackErr.Set(true)
					feedback.Set("验证失败：" + err.Error())
					return
				}
				newCfg := teslamate.Config{
					GrafanaURL:     u,
					APIKey:         k,
					DatasourceUID:  ds.UID,
					DatasourceType: ds.Type,
				}
				if err := app.SaveConfig(newCfg); err != nil {
					feedbackErr.Set(true)
					feedback.Set("保存失败：" + err.Error())
					return
				}
				feedbackErr.Set(false)
				feedback.Set("验证并保存成功（数据源：" + ds.Type + "）")
				if initMode {
					app.ResetTo(Route{Name: RouteHome})
				}
			})
		}()
	}

	var onBack func()
	if !initMode {
		onBack = app.Back
	}

	return core.Scroll{
		Style: core.Style{
			FlexGrow:   1,
			Background: colBgHome,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		Children: []core.Node{
			NavHeader("Temate", "设置", onBack, nil),
			core.VStack(
				core.Style{Padding: core.Symmetric(10, 16), Gap: 14},
				// Disclaimer card
				whiteCard(14,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, Gap: 8},
						core.Icon{SVGFunc: lucide.FileText, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: colBlue}},
						core.Text{Content: "免责声明：APP 数据仅供参考，具体数值请以车内展示数据为准。", Style: core.Style{FontSize: 12, Color: colMuted2, FlexGrow: 1}},
					),
				),

				// Server Config Card
				whiteCard(18,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, Gap: 8},
						core.Icon{SVGFunc: lucide.ShieldCheck, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: colBlue}},
						core.Text{Content: "服务器配置", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, Color: colTextDark}},
					),
					core.VStack(
						core.Style{Gap: 6},
						core.Text{Content: "服务端 URL", Style: core.Style{FontSize: 13, Color: colMuted}},
						ui.Input{
							TestID:      "setting-url-input",
							Placeholder: "http://192.168.1.2:3000",
							Value:       grafanaURL.Get,
							OnChange:    grafanaURL.Set,
							Style: core.Style{
								Background:       colSubCard,
								Color:            colTextDark,
								PlaceholderColor: colMuted,
								CaretColor:       colBlue,
								BorderColor:      colBorder,
								CornerRadius:     9,
							},
						},
					),
					core.VStack(
						core.Style{Gap: 6},
						core.Text{Content: "Token", Style: core.Style{FontSize: 13, Color: colMuted}},
						ui.Input{
							TestID:      "setting-token-input",
							Placeholder: "请输入 Grafana Service Account Token",
							Multiline:   true,
							Value:       apiKey.Get,
							OnChange:    apiKey.Set,
							Style: core.Style{
								Height:           core.Pt(86),
								Background:       colSubCard,
								Color:            colTextDark,
								PlaceholderColor: colMuted,
								CaretColor:       colBlue,
								BorderColor:      colBorder,
								CornerRadius:     9,
							},
						},
					),
					core.Show{
						When: func() bool { return feedback.Get() != "" },
						Then: func(*core.Scope) core.Node {
							return core.Text{
								TestID:      "setting-feedback",
								ContentFunc: feedback.Get,
								StyleFunc: func() core.Style {
									c := colGreen
									if feedbackErr.Get() {
										c = colRed
									}
									return core.Style{FontSize: 12, Color: c}
								},
							}
						},
					},
					core.View{
						Role:    core.RoleButton,
						TestID:  "setting-save-btn",
						Label:   "验证并保存设置",
						OnPress: func(core.PressEvent) {
							if !saving.GetUntracked() {
								handleSave()
							}
						},
						Style: core.Style{
							Direction:      core.Row,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Gap:            6,
							MinHeight:      core.Pt(44),
							Background:     core.RGB(0x1989fa),
							CornerRadius:   10,
							BorderCurve:    core.BorderCurveContinuous,
							Active:         &core.Style{Opacity: core.Alpha(0.8)},
						},
						Children: []core.Node{
							core.Icon{SVGFunc: lucide.ShieldCheck, Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), Color: colCard}},
							core.Text{
								ContentFunc: func() string {
									if saving.Get() {
										return "验证中…"
									}
									return "验证并保存设置"
								},
								Style: core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, Color: colCard},
							},
						},
					},
					core.Show{
						When: func() bool { return initMode },
						Then: func(*core.Scope) core.Node {
							return ui.Button{
								TestID:  "setting-open-dashcam",
								Variant: ui.ButtonSecondary,
								Text:    "直接使用行车记录仪（无需配置 Grafana）",
								OnPress: func() { app.Push(Route{Name: RouteUsbConnect}) },
							}
						},
					},
				),

				// Car & Notification Settings Card
				whiteCard(18,
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						core.Text{Content: "通知设置", Style: core.Style{FontSize: 16, FontWeight: core.FontWeightBold, Color: colTextDark}},
						core.Icon{SVGFunc: lucide.Car, Style: core.Style{Width: core.Pt(20), Height: core.Pt(20), Color: colBlue}},
					),
					hDivider(),
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(4, 2)},
						core.Text{Content: "行程通知", Style: core.Style{FontSize: 14, Color: colTextDark}},
						ui.Switch{
							Label:   "行程通知",
							Checked: tripNotify.Get,
							OnChange: func(v bool) {
								tripNotify.Set(v)
								if v {
									_ = app.Storage.SetItem(storageNotifyTripKey, "true")
								} else {
									_ = app.Storage.SetItem(storageNotifyTripKey, "false")
								}
							},
						},
					),
					core.HStack(
						core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Padding: core.Symmetric(4, 2)},
						core.Text{Content: "充电通知", Style: core.Style{FontSize: 14, Color: colTextDark}},
						ui.Switch{
							Label:   "充电通知",
							Checked: chargeNotify.Get,
							OnChange: func(v bool) {
								chargeNotify.Set(v)
								if v {
									_ = app.Storage.SetItem(storageNotifyChargeKey, "true")
								} else {
									_ = app.Storage.SetItem(storageNotifyChargeKey, "false")
								}
							},
						},
					),
				),
			),
		},
	}
}
