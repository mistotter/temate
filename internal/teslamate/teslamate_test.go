package teslamate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGrafanaDatasourceAndQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/datasources":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"uid": "other", "type": "prometheus", "isDefault": false},
				{"uid": "pg-main", "type": "postgres", "isDefault": true},
			})
		case "/api/ds/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": map[string]any{
					"A": map[string]any{
						"status": 200,
						"frames": []any{
							map[string]any{
								"schema": map[string]any{
									"refId": "A",
									"fields": []any{
										map[string]any{"name": "drive_id"},
										map[string]any{"name": "distance_km"},
										map[string]any{"name": "start_address"},
									},
								},
								"data": map[string]any{
									"values": []any{
										[]any{101, 102},
										[]any{12.5, 34.8},
										[]any{"Home", "Office"},
									},
								},
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ds, err := FetchDefaultDatasource(context.Background(), srv.Client(), srv.URL+"/", "secret-key")
	if err != nil {
		t.Fatalf("FetchDefaultDatasource failed: %v", err)
	}
	if ds.UID != "pg-main" || ds.Type != "postgres" {
		t.Fatalf("unexpected datasource: %+v", ds)
	}

	client := &Client{
		Config: Config{
			GrafanaURL:     srv.URL,
			APIKey:         "secret-key",
			DatasourceUID:  ds.UID,
			DatasourceType: ds.Type,
		},
		HTTPClient: srv.Client(),
	}
	trips, err := client.FetchTripRecords(context.Background(), 0, 20)
	if err != nil {
		t.Fatalf("FetchTripRecords failed: %v", err)
	}
	if len(trips) != 2 || trips[0].ID != 101 || trips[0].StartAddress != "Home" || trips[0].DistanceKm == nil || *trips[0].DistanceKm != 12.5 {
		t.Fatalf("unexpected trips: %+v", trips)
	}
}
