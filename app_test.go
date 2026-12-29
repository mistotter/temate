package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"temate/internal/teslamate"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestUnconfiguredRedirectsToSettingsAndOpensDashcam(t *testing.T) {
	app := nsgotest.Start(t, Root)
	if title := app.Find("id:nav-title").Text; title != "设置" {
		t.Fatalf("expected unconfigured app to land on 设置, got %q", title)
	}
	app.Find("id:setting-url-input")
	app.Find("id:setting-token-input")
	app.Press("id:setting-open-dashcam")
	if title := app.Find("id:usb-title").Text; !strings.Contains(title, "U盘") {
		t.Fatalf("expected UsbConnectView, got %q", title)
	}
}

func TestConfiguredHomeAndNavigationAcrossViews(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": map[string]any{
				"A": map[string]any{
					"status": 200,
					"frames": []any{
						map[string]any{
							"schema": map[string]any{"refId": "A", "fields": []any{}},
							"data":   map[string]any{"values": []any{}},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	cfgRaw, _ := json.Marshal(teslamate.Config{
		GrafanaURL:     srv.URL,
		APIKey:         "test-token",
		DatasourceUID:  "pg-1",
		DatasourceType: "postgres",
	})

	wrapped := func(cx *core.Scope) core.Node {
		_ = cx.Storage().SetItem(storageGrafanaConfigKey, string(cfgRaw))
		return Root(cx)
	}

	app := nsgotest.Start(t, wrapped)
	if title := app.Find("id:home-title").Text; title != "Temate" {
		t.Fatalf("expected HomeView title Temate, got %q", title)
	}

	// Verify navigating into each top-level feature view and back.
	cases := []struct {
		btnID     string
		wantTitle string
	}{
		{"id:action-trip-report", "行程报告"},
		{"id:action-trip-record", "行程记录"},
		{"id:action-charge-record", "充电记录"},
		{"id:action-park-record", "停车记录"},
		{"id:home-tire-card", "胎压状态"},
		{"id:home-setting-btn", "设置"},
	}
	for _, tc := range cases {
		app.Press(tc.btnID)
		if got := app.Find("id:nav-title").Text; got != tc.wantTitle {
			t.Fatalf("after pressing %s got nav title %q, want %q", tc.btnID, got, tc.wantTitle)
		}
		app.Press("id:nav-back")
		app.Find("id:home-title")
	}
}
