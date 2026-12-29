package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func UsbConnectView(cx *core.Scope, app *AppState) core.Node {
	selecting := core.NewSignal(cx, false)
	errMsg := core.NewSignal(cx, "")

	chooseFolder := func() {
		if selecting.GetUntracked() {
			return
		}
		selecting.Set(true)
		errMsg.Set("")
		cx.PickDirectories(core.PickDirectoriesOptions{
			Title:   "选择 TeslaCam 文件夹",
			Button:  "选择文件夹",
			Persist: true,
		}, func(dirs []core.Directory, err error) {
			selecting.Set(false)
			if err != nil {
				errMsg.Set("无法打开文件夹选择器：" + err.Error())
				return
			}
			if len(dirs) == 0 {
				return
			}
			dir := dirs[0]
			if dir.Token != "" {
				_ = app.Storage.SetItem(storageDirTokenKey, dir.Token)
			}
			cp := dir
			app.PickedDir.Set(&cp)
			app.Replace(Route{Name: RouteDashcam})
		})
	}

	return core.VStack(
		core.Style{
			FlexGrow:   1,
			Background: colCard,
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
		},
		NavHeader("Temate", "", app.Back, nil),
		core.VStack(
			core.Style{
				FlexGrow:       1,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Padding:        core.Symmetric(32, 24),
				Gap:            16,
			},
			svgIcon("usb/drive.svg", 92, 92),
			core.Text{TestID: "usb-title", Content: "车机U盘连接", Style: core.Style{FontSize: 21, FontWeight: core.FontWeightSemibold, Color: colText}},
			core.Text{Content: "请连接 U 盘后选择包含 TeslaCam 的文件夹", Style: core.Style{FontSize: 13, Color: colMuted2}},
			core.View{
				Role:    core.RoleButton,
				TestID:  "usb-pick-folder",
				Label:   "选择U盘文件夹",
				OnPress: func(core.PressEvent) { chooseFolder() },
				Style: core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
					Gap:            8,
					MinHeight:      core.Pt(46),
					Padding:        core.Symmetric(0, 26),
					Background:     colBlue,
					CornerRadius:   12,
					BorderCurve:    core.BorderCurveContinuous,
					Shadows:        shadowPill,
					Active:         &core.Style{Opacity: core.Alpha(0.75)},
				},
				Children: []core.Node{
					svgIcon("usb/folder.svg", 18, 18),
					core.Text{
						ContentFunc: func() string {
							if selecting.Get() {
								return "正在选择…"
							}
							return "选择U盘文件夹"
						},
						Style: core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: colCard},
					},
				},
			},
			core.Show{
				When: func() bool { return app.PickedDir.Get() != nil },
				Then: func(*core.Scope) core.Node {
					return ui.Button{
						TestID:  "usb-open-saved",
						Variant: ui.ButtonSecondary,
						TextFunc: func() string {
							if d := app.PickedDir.Get(); d != nil {
								return "继续打开已授权目录：" + d.Name
							}
							return "进入行车记录仪"
						},
						OnPress: func() { app.Replace(Route{Name: RouteDashcam}) },
					}
				},
			},
			core.Show{
				When: func() bool { return errMsg.Get() != "" },
				Then: func(*core.Scope) core.Node {
					return core.Text{ContentFunc: errMsg.Get, Style: core.Style{FontSize: 12, Color: colRed}}
				},
			},
		),
	)
}
