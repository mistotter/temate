// Command Temate is an NSGo cross-platform TeslaMate & Dashcam companion app.
package main

import (
	"encoding/json"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"temate/internal/teslamate"
)

const (
	storageGrafanaConfigKey = "temate.grafana.config"
	storageCarInfoKey       = "temate.car.info"
	storageDirTokenKey      = "temate.dashcam.dir_token"
	storageNotifyTripKey    = "temate.notify.trip"
	storageNotifyChargeKey  = "temate.notify.charge"
)

// RouteName identifies each screen in the Temate app.
type RouteName string

const (
	RouteHome           RouteName = "home"
	RouteSetting        RouteName = "setting"
	RouteUsbConnect     RouteName = "usb-connect"
	RouteDashcam        RouteName = "dashcam"
	RouteTripReport     RouteName = "trip-report"
	RouteTripRecord     RouteName = "trip-record"
	RouteTripStatistics RouteName = "trip-statistics"
	RouteChargeRecord   RouteName = "charge-record"
	RouteChargeDetails  RouteName = "charge-details"
	RouteParkRecord     RouteName = "park-record"
	RouteTirePressure   RouteName = "tire-pressure"
)

// Route describes the active screen and optional parameters.
type Route struct {
	Name     RouteName
	ID       int64
	InitMode bool
}

// AppState holds global navigation, Grafana config, and picked USB directory state.
type AppState struct {
	Storage   core.Storage
	Stack     *core.Signal[[]Route]
	Config    *core.Signal[teslamate.Config]
	CarInfo   *core.Signal[teslamate.CarInfo]
	PickedDir *core.Signal[*core.Directory]
}

func (a *AppState) CurrentRoute() Route {
	s := a.Stack.Get()
	if len(s) == 0 {
		return Route{Name: RouteHome}
	}
	return s[len(s)-1]
}

func (a *AppState) Client() *teslamate.Client {
	return teslamate.NewClient(a.Config.GetUntracked())
}

func (a *AppState) Push(r Route) {
	if r.Name != RouteSetting && r.Name != RouteUsbConnect && r.Name != RouteDashcam && !a.Config.GetUntracked().Valid() {
		r = Route{Name: RouteSetting, InitMode: true}
	}
	a.Stack.Update(func(prev []Route) []Route {
		next := make([]Route, len(prev)+1)
		copy(next, prev)
		next[len(prev)] = r
		return next
	})
}

func (a *AppState) Replace(r Route) {
	if r.Name != RouteSetting && r.Name != RouteUsbConnect && r.Name != RouteDashcam && !a.Config.GetUntracked().Valid() {
		r = Route{Name: RouteSetting, InitMode: true}
	}
	a.Stack.Update(func(prev []Route) []Route {
		if len(prev) == 0 {
			return []Route{r}
		}
		next := make([]Route, len(prev))
		copy(next, prev)
		next[len(next)-1] = r
		return next
	})
}

func (a *AppState) ResetTo(r Route) {
	a.Stack.Set([]Route{r})
}

func (a *AppState) Back() {
	a.Stack.Update(func(prev []Route) []Route {
		if len(prev) <= 1 {
			if a.Config.GetUntracked().Valid() {
				return []Route{{Name: RouteHome}}
			}
			return prev
		}
		next := make([]Route, len(prev)-1)
		copy(next, prev[:len(prev)-1])
		return next
	})
}

func (a *AppState) SaveConfig(cfg teslamate.Config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := a.Storage.SetItem(storageGrafanaConfigKey, string(raw)); err != nil {
		return err
	}
	a.Config.Set(cfg)
	return nil
}

func (a *AppState) SaveCarInfo(info teslamate.CarInfo) {
	if info.Empty() || info == a.CarInfo.GetUntracked() {
		return
	}
	a.CarInfo.Set(info)
	if raw, err := json.Marshal(info); err == nil {
		_ = a.Storage.SetItem(storageCarInfoKey, string(raw))
	}
}

func loadStoredCarInfo(s core.Storage) teslamate.CarInfo {
	raw, ok := s.GetItem(storageCarInfoKey)
	if !ok || raw == "" {
		return teslamate.CarInfo{}
	}
	var info teslamate.CarInfo
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return teslamate.CarInfo{}
	}
	return info
}

func loadStoredConfig(s core.Storage) teslamate.Config {
	raw, ok := s.GetItem(storageGrafanaConfigKey)
	if !ok || raw == "" {
		return teslamate.Config{}
	}
	var cfg teslamate.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return teslamate.Config{}
	}
	return cfg
}

// Root mounts the Temate application with route guard and full screen stack.
func Root(cx *core.Scope) core.Node {
	// Lock app chrome and ui.* semantic colors to light mode to match Temate's light design system,
	// avoiding white-on-light text when the host OS is in Dark Mode.
	cx.SetAppearance(core.AppearanceLight)

	storage := cx.Storage()
	initialCfg := loadStoredConfig(storage)

	initialRoute := Route{Name: RouteHome}
	if !initialCfg.Valid() {
		initialRoute = Route{Name: RouteSetting, InitMode: true}
	}

	app := &AppState{
		Storage:   storage,
		Stack:     core.NewSignalFunc(cx, []Route{initialRoute}, nil),
		Config:    core.NewSignal(cx, initialCfg),
		CarInfo:   core.NewSignal(cx, loadStoredCarInfo(storage)),
		PickedDir: core.NewSignal[*core.Directory](cx, nil),
	}

	// Reopen persisted TeslaCam directory grant in the background if available.
	if savedToken, ok := storage.GetItem(storageDirTokenKey); ok && savedToken != "" {
		cx.OpenDirectory(savedToken, func(dir core.Directory, err error) {
			if err != nil {
				storage.RemoveItem(storageDirTokenKey)
				return
			}
			if dir.Token != "" && dir.Token != savedToken {
				_ = storage.SetItem(storageDirTokenKey, dir.Token)
			}
			cp := dir
			app.PickedDir.Set(&cp)
		})
	}

	return core.View{
		Style: core.Style{FlexGrow: 1, Background: colBgPage},
		Children: []core.Node{
			core.Dynamic(func(sub *core.Scope) core.Node {
				r := app.CurrentRoute()
				switch r.Name {
				case RouteHome:
					return HomeView(sub, app)
				case RouteSetting:
					return SettingView(sub, app, r.InitMode)
				case RouteUsbConnect:
					return UsbConnectView(sub, app)
				case RouteDashcam:
					return DashcamView(sub, app)
				case RouteTripReport:
					return TripReportView(sub, app)
				case RouteTripRecord:
					return TripRecordView(sub, app)
				case RouteTripStatistics:
					return TripStatisticsView(sub, app, r.ID)
				case RouteChargeRecord:
					return ChargeRecordView(sub, app)
				case RouteChargeDetails:
					return ChargeDetailsView(sub, app, r.ID)
				case RouteParkRecord:
					return ParkRecordView(sub, app)
				case RouteTirePressure:
					return TirePressureView(sub, app)
				default:
					return HomeView(sub, app)
				}
			}),
		},
	}
}

func main() { nsgo.Run(Root) }
