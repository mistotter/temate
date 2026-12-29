package teslamate

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

// CarInfo holds static vehicle configuration from TeslaMate's cars table.
type CarInfo struct {
	Model         string `json:"model"`
	ExteriorColor string `json:"exteriorColor"`
	WheelType     string `json:"wheelType"`
	TrimBadging   string `json:"trimBadging"`
	VIN           string `json:"vin"`
}

// Empty reports whether no vehicle identification fields are populated.
func (c CarInfo) Empty() bool {
	return strings.TrimSpace(c.Model) == "" &&
		strings.TrimSpace(c.ExteriorColor) == "" &&
		strings.TrimSpace(c.WheelType) == "" &&
		strings.TrimSpace(c.VIN) == ""
}

// HomeSummary aggregates all dashboard cards shown on HomeView.
type HomeSummary struct {
	Car            CarInfo
	State          string
	StateStartTime time.Time
	HasStateStart  bool
	Version        string
	RangeKm        int
	TodayKm        float64
	InsideTempC    int
	OutsideTempC   int
	BatteryLevel   int
	TotalKm        float64
	LocationTime   time.Time
	HasLocation    bool
	Latitude       float64
	Longitude      float64
	TireFL         float64
	TireFR         float64
	TireRL         float64
	TireRR         float64
	Monthly        []MonthlyMileage
}

// MonthlyMileage represents one month bar in the 6-month mileage card.
type MonthlyMileage struct {
	MonthLabel string
	DistanceKm float64
}

// StateInterval is one contiguous vehicle state segment in the 24h timeline.
type StateInterval struct {
	State   string
	StartMs int64
	EndMs   int64
}

// CarStateHistory holds the 24h timeline bounds and resolved intervals.
type CarStateHistory struct {
	WindowStartMs int64
	WindowEndMs   int64
	Intervals     []StateInterval
}

// TripRecordItem is one card on TripRecordView.
type TripRecordItem struct {
	ID            int64
	StartMs       int64
	EndMs         int64
	HasEnd        bool
	DistanceKm    *float64
	AvgSpeedKm    *float64
	DurationMin   *float64
	StartAddress  string
	EndAddress    string
	BatteryStart  *float64
	BatteryEnd    *float64
	RangeStartKm  *float64
	RangeEndKm    *float64
	Efficiency    *float64
	ConsumptionKW *float64
}

// TripCurvePoint is one telemetry sample on TripDataChart.
type TripCurvePoint struct {
	TimeMs  int64
	Speed   *float64
	Power   *float64
	Battery *float64
}

// TripStatistics holds detail metrics and curves for TripStatisticsView.
type TripStatistics struct {
	DriveID        int64
	StartAddress   string
	EndAddress     string
	DurationMin    *float64
	DistanceKm     *float64
	BatteryStart   *float64
	BatteryEnd     *float64
	RangeStartKm   *float64
	RangeEndKm     *float64
	OutsideTempC   *float64
	AvgSpeedKm     *float64
	MaxSpeedKm     *float64
	PowerMaxKW     *float64
	EfficiencyWhKm *float64
	ConsumptionKWh *float64
	RecoveredKWh   *float64
	ElevationUpM   *float64
	ElevationDownM *float64
	Curve          []TripCurvePoint
}

// TripReportStats holds monthly KPI summary for TripReportView.
type TripReportStats struct {
	Trips            int
	MileageKm        float64
	DriveTimeHours   float64
	EnergyConsumption float64
	Charges          int
	ChargedKWh       float64
	TotalConsumption float64
	DriveConsumption float64
	ParkConsumption  float64
}

// CalendarDayDetail is one day's drive/charge stats in TripReportView.
type CalendarDayDetail struct {
	Day       int
	MileageKm float64
	HasDrive  bool
	HasCharge bool
}

// ChargeRecordItem is one card on ChargeRecordView.
type ChargeRecordItem struct {
	ID           int64
	Location     string
	ChargeType   string // "DC", "AC", or ""
	StartMs      *int64
	EndMs        *int64
	EnergyAdded  *float64
	EnergyUsed   *float64
	DurationMin  *float64
	BatteryStart *float64
	BatteryEnd   *float64
	RangeAddedKm *float64
	StartRangeKm *float64
	EndRangeKm   *float64
	MaxPowerKW   *float64
}

// ChargeCurvePoint is one sample on ChargeDataChart & progress timeline.
type ChargeCurvePoint struct {
	TimeMs  int64
	Power   *float64
	Battery *float64
	RangeKm *float64
}

// ChargeDetails holds summary and sample curve for ChargeDetailsView.
type ChargeDetails struct {
	Summary ChargeRecordItem
	Curve   []ChargeCurvePoint
}

// ParkRecordItem is one card on ParkRecordView.
type ParkRecordItem struct {
	ID              string
	StartMs         *int64
	EndMs           *int64
	IsOngoing       bool
	DurationMin     *float64
	Address         string
	BatteryStart    *float64
	BatteryEnd      *float64
	RangeStartKm    *float64
	RangeEndKm      *float64
	ConsumptionKWh  *float64
	PowerW          *float64
	SleepRatio      *float64
	SleepIncomplete bool
}

// TirePressureSample is one drive's 5th complete TPMS sample.
type TirePressureSample struct {
	DriveID    int64
	DateMs     *int64
	FrontLeft  *float64
	FrontRight *float64
	RearLeft   *float64
	RearRight  *float64
}

func optFloat(r Row, key string) *float64 {
	v, ok := r.Float64(key)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	return &v
}

func optInt64(r Row, key string) *int64 {
	v, ok := r.Int64(key)
	if !ok {
		return nil
	}
	return &v
}

// FetchHomeSummary runs all dashboard queries concurrently.
func (c *Client) FetchHomeSummary(ctx context.Context) (HomeSummary, error) {
	var out HomeSummary
	var mu sync.Mutex
	var firstErr error
	setErr := func(err error) {
		if err == nil {
			return
		}
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	run := func(sql string, handle func(rows []Row)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := c.Query(ctx, sql)
			if err != nil {
				setErr(err)
				return
			}
			mu.Lock()
			handle(res.Data)
			mu.Unlock()
		}()
	}

	run(`SELECT COALESCE(model, '') AS model, COALESCE(exterior_color, '') AS exterior_color, COALESCE(wheel_type, '') AS wheel_type, COALESCE(trim_badging, '') AS trim_badging, COALESCE(vin, '') AS vin FROM cars WHERE id = 1 LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			r := rows[0]
			out.Car = CarInfo{
				Model:         strings.TrimSpace(r.String("model")),
				ExteriorColor: strings.TrimSpace(r.String("exterior_color")),
				WheelType:     strings.TrimSpace(r.String("wheel_type")),
				TrimBadging:   strings.TrimSpace(r.String("trim_badging")),
				VIN:           strings.TrimSpace(r.String("vin")),
			}
		}
	})
	run(`SELECT state, start_date FROM states WHERE car_id = 1 ORDER BY start_date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			out.State = rows[0].String("state")
			if t, ok := rows[0].Time("start_date"); ok {
				out.StateStartTime = t
				out.HasStateStart = true
			}
		}
	})
	run(`SELECT version FROM updates WHERE car_id = 1 ORDER BY start_date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			fields := strings.Fields(rows[0].String("version"))
			if len(fields) > 0 {
				out.Version = fields[0]
			}
		}
	})
	run(`SELECT convert_km(rated_battery_range_km, 'km') AS range_km FROM positions WHERE car_id = 1 AND rated_battery_range_km IS NOT NULL ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			if v, ok := rows[0].Float64("range_km"); ok {
				out.RangeKm = int(math.Floor(v))
			}
		}
	})
	run(`SELECT convert_km((max(odometer) - min(odometer))::numeric, 'km') AS consumption_km FROM positions WHERE car_id = '1' AND date >= (CURRENT_DATE - INTERVAL '8 hour') AND date < (CURRENT_DATE + INTERVAL '1 day' - INTERVAL '8 hour')`, func(rows []Row) {
		if len(rows) > 0 {
			if v, ok := rows[0].Float64("consumption_km"); ok {
				out.TodayKm = math.Round(v*10) / 10
			}
		}
	})
	run(`SELECT convert_celsius(outside_temp, 'C') AS driver_temperature_c, convert_celsius(inside_temp, 'C') AS inside_temperature_c FROM positions WHERE driver_temp_setting IS NOT NULL AND inside_temp IS NOT NULL AND car_id = '1' ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			if v, ok := rows[0].Float64("driver_temperature_c"); ok {
				out.OutsideTempC = int(math.Round(v))
			}
			if v, ok := rows[0].Float64("inside_temperature_c"); ok {
				out.InsideTempC = int(math.Round(v))
			}
		}
	})
	run(`SELECT battery_level, date FROM (SELECT battery_level, date FROM positions WHERE car_id = '1' ORDER BY date DESC LIMIT 1) pos UNION ALL SELECT battery_level, date FROM (SELECT battery_level, date FROM charges c JOIN charging_processes p ON p.id = c.charging_process_id WHERE p.car_id = '1' ORDER BY date DESC LIMIT 1) chg ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			if v, ok := rows[0].Float64("battery_level"); ok {
				out.BatteryLevel = int(math.Round(v))
			}
		}
	})
	run(`SELECT convert_km(odometer::numeric, 'km') AS "odometer_km" FROM positions WHERE car_id = 1 AND ideal_battery_range_km IS NOT NULL ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			if v, ok := rows[0].Float64("odometer_km"); ok {
				out.TotalKm = math.Round(v*10) / 10
			}
		}
	})
	run(`SELECT tpms_pressure_fl, tpms_pressure_fr, tpms_pressure_rl, tpms_pressure_rr FROM positions WHERE car_id = 1 AND tpms_pressure_fl IS NOT NULL ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			r := rows[0]
			if v, ok := r.Float64("tpms_pressure_fl"); ok {
				out.TireFL = math.Round(v*10) / 10
			}
			if v, ok := r.Float64("tpms_pressure_fr"); ok {
				out.TireFR = math.Round(v*10) / 10
			}
			if v, ok := r.Float64("tpms_pressure_rl"); ok {
				out.TireRL = math.Round(v*10) / 10
			}
			if v, ok := r.Float64("tpms_pressure_rr"); ok {
				out.TireRR = math.Round(v*10) / 10
			}
		}
	})
	run(`SELECT latitude, longitude, date FROM positions WHERE car_id = 1 AND latitude IS NOT NULL AND longitude IS NOT NULL ORDER BY date DESC LIMIT 1`, func(rows []Row) {
		if len(rows) > 0 {
			r := rows[0]
			if t, ok := r.Time("date"); ok {
				out.LocationTime = t.Local()
				out.HasLocation = true
			}
			out.Latitude, _ = r.Float64("latitude")
			out.Longitude, _ = r.Float64("longitude")
		}
	})
	run(`
		WITH data AS (
			SELECT duration_min > 1 AND distance > 1 AND
				(start_position.usable_battery_level IS NULL OR (end_position.battery_level - end_position.usable_battery_level) = 0) AS is_sufficiently_precise,
				NULLIF(GREATEST(start_ideal_range_km - end_ideal_range_km, 0), 0) AS range_diff,
				date_trunc('month', start_date::TIMESTAMP) AS local_period, drives.*
			FROM drives
			LEFT JOIN positions start_position ON start_position_id = start_position.id
			LEFT JOIN positions end_position ON end_position_id = end_position.id
		)
		SELECT EXTRACT(EPOCH FROM date_trunc('month', local_period)) * 1000 AS date_from,
			EXTRACT(EPOCH FROM date_trunc('month', local_period + ('1 month')::INTERVAL)) * 1000 AS date_to,
			to_char(local_period, 'YYYY Month') AS display, local_period AS date,
			sum(duration_min) * 60 AS sum_duration_h,
			convert_km(max(end_km)::integer - min(start_km)::integer, 'km') AS sum_distance_km,
			count(*) AS cnt,
			sum(distance) / sum(range_diff) AS efficiency
		FROM data
		WHERE car_id = 1
			AND start_date >= date_trunc('month', CURRENT_DATE::timestamp) - INTERVAL '5 months'
			AND start_date < date_trunc('month', CURRENT_DATE::timestamp) + INTERVAL '1 month'
		GROUP BY date
		ORDER BY date
	`, func(rows []Row) {
		for _, r := range rows {
			dist, _ := r.Float64("sum_distance_km")
			label := "--"
			if t, ok := r.Time("date"); ok {
				label = fmt.Sprintf("%02d月", int(t.Local().Month()))
			}
			out.Monthly = append(out.Monthly, MonthlyMileage{
				MonthLabel: label,
				DistanceKm: math.Round(dist),
			})
		}
	})

	wg.Wait()
	return out, firstErr
}

// FetchCarStateHistory retrieves the 24-hour vehicle state timeline.
func (c *Client) FetchCarStateHistory(ctx context.Context) (CarStateHistory, error) {
	const rawSQL = `
        WITH window_bounds AS (
            SELECT
                NOW() - INTERVAL '24 hours' AS window_start,
                NOW() AS window_end,
                NOW() - INTERVAL '31 days' AS lookback_start
        ), state_events AS (
            SELECT s.start_date AS event_date, LOWER(s.state::text) AS state,
                CASE
                    WHEN LOWER(s.state::text) = 'offline' THEN 3
                    WHEN LOWER(s.state::text) = 'asleep' THEN 4
                    WHEN LOWER(s.state::text) = 'online' THEN 5
                    WHEN LOWER(s.state::text) = 'driving' THEN 1
                    WHEN LOWER(s.state::text) = 'charging' THEN 2
                    WHEN LOWER(s.state::text) = 'updating' THEN 6
                    ELSE -1
                END AS event_order
            FROM states s CROSS JOIN window_bounds bounds
            WHERE s.car_id = 1 AND s.start_date <= bounds.window_end
              AND (s.start_date >= bounds.lookback_start OR COALESCE(s.end_date, bounds.window_end) > bounds.window_start)
            UNION ALL
            SELECT d.start_date + INTERVAL '1 second', 'driving', 1
            FROM drives d CROSS JOIN window_bounds bounds
            WHERE d.car_id = 1 AND d.start_date <= bounds.window_end
              AND (d.start_date >= bounds.lookback_start OR COALESCE(d.end_date, bounds.window_end) > bounds.window_start)
            UNION ALL
            SELECT d.end_date, 'online', 0
            FROM drives d CROSS JOIN window_bounds bounds
            WHERE d.car_id = 1 AND d.end_date IS NOT NULL AND d.end_date >= bounds.lookback_start AND d.end_date <= bounds.window_end
            UNION ALL
            SELECT cp.start_date + INTERVAL '1 second', 'charging', 2
            FROM charging_processes cp CROSS JOIN window_bounds bounds
            WHERE cp.car_id = 1 AND cp.start_date <= bounds.window_end
              AND (cp.start_date >= bounds.lookback_start OR COALESCE(cp.end_date, bounds.window_end) > bounds.window_start)
            UNION ALL
            SELECT cp.end_date, 'online', 0
            FROM charging_processes cp CROSS JOIN window_bounds bounds
            WHERE cp.car_id = 1 AND cp.end_date IS NOT NULL AND cp.end_date >= bounds.lookback_start AND cp.end_date <= bounds.window_end
            UNION ALL
            SELECT u.start_date + INTERVAL '1 second', 'updating', 6
            FROM updates u CROSS JOIN window_bounds bounds
            WHERE u.car_id = 1 AND u.start_date <= bounds.window_end
              AND (u.start_date >= bounds.lookback_start OR COALESCE(u.end_date, bounds.window_end) > bounds.window_start)
            UNION ALL
            SELECT u.end_date, 'online', 0
            FROM updates u CROSS JOIN window_bounds bounds
            WHERE u.car_id = 1 AND u.end_date IS NOT NULL AND u.end_date >= bounds.lookback_start AND u.end_date <= bounds.window_end
        ), collapsed_events AS (
            SELECT DISTINCT ON (event_date) event_date, state
            FROM state_events WHERE event_date IS NOT NULL AND event_order >= 0
            ORDER BY event_date ASC, event_order DESC
        ), seed_event AS (
            SELECT bounds.window_start AS event_date, previous.state
            FROM window_bounds bounds
            CROSS JOIN LATERAL (
                SELECT state FROM collapsed_events event
                WHERE event.event_date <= bounds.window_start
                ORDER BY event.event_date DESC LIMIT 1
            ) previous
        ), relevant_events AS (
            SELECT event_date, state FROM seed_event
            UNION ALL
            SELECT event.event_date, event.state
            FROM collapsed_events event CROSS JOIN window_bounds bounds
            WHERE event.event_date > bounds.window_start AND event.event_date <= bounds.window_end
        ), resolved_intervals AS (
            SELECT event_date AS start_date,
                LEAD(event_date, 1, (SELECT window_end FROM window_bounds)) OVER (ORDER BY event_date) AS end_date,
                state
            FROM relevant_events
        )
        SELECT state,
            EXTRACT(EPOCH FROM start_date) * 1000 AS start_ms,
            EXTRACT(EPOCH FROM end_date) * 1000 AS end_ms,
            EXTRACT(EPOCH FROM bounds.window_start) * 1000 AS window_start_ms,
            EXTRACT(EPOCH FROM bounds.window_end) * 1000 AS window_end_ms
        FROM window_bounds bounds
        LEFT JOIN resolved_intervals ON end_date > start_date
        ORDER BY start_date ASC
	`
	res, err := c.Query(ctx, rawSQL)
	if err != nil {
		return CarStateHistory{}, err
	}
	if len(res.Data) == 0 {
		return CarStateHistory{}, errors.New("车辆状态时间范围无效")
	}
	wStart, ok1 := res.Data[0].Int64("window_start_ms")
	wEnd, ok2 := res.Data[0].Int64("window_end_ms")
	if !ok1 || !ok2 || wEnd <= wStart {
		return CarStateHistory{}, errors.New("车辆状态时间范围无效")
	}
	var intervals []StateInterval
	for _, r := range res.Data {
		st := r.String("state")
		if st == "" {
			continue
		}
		sMs, okS := r.Int64("start_ms")
		eMs, okE := r.Int64("end_ms")
		if !okS || !okE || eMs <= sMs {
			continue
		}
		intervals = append(intervals, StateInterval{State: st, StartMs: sMs, EndMs: eMs})
	}
	return CarStateHistory{
		WindowStartMs: wStart,
		WindowEndMs:   wEnd,
		Intervals:     intervals,
	}, nil
}

// FetchTripRecords fetches paginated drive history.
func (c *Client) FetchTripRecords(ctx context.Context, offset, limit int) ([]TripRecordItem, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rawSQL := fmt.Sprintf(`
        WITH data AS (
            SELECT
                round(extract(epoch FROM start_date)) * 1000 AS start_date_ts,
                round(extract(epoch FROM end_date)) * 1000 AS end_date_ts,
                drives.id AS drive_id,
                start_date,
                COALESCE(start_geofence.name, CONCAT_WS(', ', COALESCE(start_address.name, nullif(CONCAT_WS(' ', start_address.road, start_address.house_number), '')), start_address.city)) AS start_address,
                COALESCE(end_geofence.name, CONCAT_WS(', ', COALESCE(end_address.name, nullif(CONCAT_WS(' ', end_address.road, end_address.house_number), '')), end_address.city)) AS end_address,
                duration_min,
                distance,
                start_rated_range_km,
                end_rated_range_km,
                start_position.battery_level AS start_battery_level,
                end_position.battery_level AS end_battery_level,
                NULLIF(GREATEST(start_rated_range_km - end_rated_range_km, 0), 0) AS range_diff,
                car.efficiency AS car_efficiency,
                distance / NULLIF(duration_min, 0) * 60 AS avg_speed
            FROM drives
            LEFT JOIN addresses start_address ON start_address_id = start_address.id
            LEFT JOIN addresses end_address ON end_address_id = end_address.id
            LEFT JOIN positions start_position ON start_position_id = start_position.id
            LEFT JOIN positions end_position ON end_position_id = end_position.id
            LEFT JOIN geofences start_geofence ON start_geofence_id = start_geofence.id
            LEFT JOIN geofences end_geofence ON end_geofence_id = end_geofence.id
            LEFT JOIN cars car ON car.id = drives.car_id
            WHERE drives.car_id = 1
                AND convert_km(distance::numeric, 'km') >= 0
                AND convert_km(distance::numeric, 'km') / NULLIF(duration_min, 0) * 60 >= 0
            ORDER BY start_date DESC, drives.id DESC
            LIMIT %d OFFSET %d
        )
        SELECT
            start_date_ts, end_date_ts, drive_id, start_address, end_address, duration_min,
            convert_km(distance::numeric, 'km') AS distance_km,
            convert_km(start_rated_range_km::numeric, 'km') AS start_range_km,
            convert_km(end_rated_range_km::numeric, 'km') AS end_range_km,
            start_battery_level AS "%% Start",
            end_battery_level AS "%% End",
            convert_km(avg_speed::numeric, 'km') AS speed_avg_km,
            (range_diff * car_efficiency) / NULLIF(distance, 0) * 1000 AS efficiency,
            range_diff * car_efficiency AS "consumption_kWh"
        FROM data
        ORDER BY start_date DESC, drive_id DESC
	`, limit, offset)

	res, err := c.Query(ctx, rawSQL)
	if err != nil {
		return nil, err
	}
	items := make([]TripRecordItem, 0, len(res.Data))
	for _, r := range res.Data {
		id, _ := r.Int64("drive_id")
		startMs, _ := r.Int64("start_date_ts")
		endMs, hasEnd := r.Int64("end_date_ts")
		items = append(items, TripRecordItem{
			ID:            id,
			StartMs:       startMs,
			EndMs:         endMs,
			HasEnd:        hasEnd,
			DistanceKm:    optFloat(r, "distance_km"),
			AvgSpeedKm:    optFloat(r, "speed_avg_km"),
			DurationMin:   optFloat(r, "duration_min"),
			StartAddress:  r.String("start_address"),
			EndAddress:    r.String("end_address"),
			BatteryStart:  optFloat(r, "% Start"),
			BatteryEnd:    optFloat(r, "% End"),
			RangeStartKm:  optFloat(r, "start_range_km"),
			RangeEndKm:    optFloat(r, "end_range_km"),
			Efficiency:    optFloat(r, "efficiency"),
			ConsumptionKW: optFloat(r, "consumption_kWh"),
		})
	}
	return items, nil
}

// FetchTripStatistics loads full metrics and time-series curves for one drive.
func (c *Client) FetchTripStatistics(ctx context.Context, driveID int64) (*TripStatistics, error) {
	if driveID <= 0 {
		return nil, errors.New("无效的行程编号")
	}
	summarySQL := fmt.Sprintf(`
        SELECT
            drives.id AS drive_id,
            COALESCE(start_geofence.name, CONCAT_WS(', ', COALESCE(start_address.name, nullif(CONCAT_WS(' ', start_address.road, start_address.house_number), '')), start_address.city)) AS start_address,
            COALESCE(end_geofence.name, CONCAT_WS(', ', COALESCE(end_address.name, nullif(CONCAT_WS(' ', end_address.road, end_address.house_number), '')), end_address.city)) AS end_address,
            duration_min,
            convert_km(distance::numeric, 'km') AS distance_km,
            start_position.battery_level AS "%% Start",
            end_position.battery_level AS "%% End",
            convert_km(start_rated_range_km::numeric, 'km') AS start_range_km,
            convert_km(end_rated_range_km::numeric, 'km') AS end_range_km,
            convert_celsius(outside_temp_avg, 'C') AS outside_temp_c,
            convert_km((distance / NULLIF(duration_min, 0) * 60)::numeric, 'km') AS speed_avg_km,
            convert_km(speed_max::numeric, 'km') AS speed_max_km,
            power_max,
            NULLIF(GREATEST(start_rated_range_km - end_rated_range_km, 0), 0) * car.efficiency / NULLIF(distance, 0) * 1000 AS efficiency,
            NULLIF(GREATEST(start_rated_range_km - end_rated_range_km, 0), 0) * car.efficiency AS "consumption_kWh"
        FROM drives
        LEFT JOIN addresses start_address ON start_address_id = start_address.id
        LEFT JOIN addresses end_address ON end_address_id = end_address.id
        LEFT JOIN positions start_position ON start_position_id = start_position.id
        LEFT JOIN positions end_position ON end_position_id = end_position.id
        LEFT JOIN geofences start_geofence ON start_geofence_id = start_geofence.id
        LEFT JOIN geofences end_geofence ON end_geofence_id = end_geofence.id
        LEFT JOIN cars car ON car.id = drives.car_id
        WHERE drives.car_id = 1 AND drives.id = %d
	`, driveID)

	sumRes, err := c.Query(ctx, summarySQL)
	if err != nil {
		return nil, err
	}
	if len(sumRes.Data) == 0 {
		return nil, nil
	}
	sr := sumRes.Data[0]
	stats := &TripStatistics{
		DriveID:        driveID,
		StartAddress:   sr.String("start_address"),
		EndAddress:     sr.String("end_address"),
		DurationMin:    optFloat(sr, "duration_min"),
		DistanceKm:     optFloat(sr, "distance_km"),
		BatteryStart:   optFloat(sr, "% Start"),
		BatteryEnd:     optFloat(sr, "% End"),
		RangeStartKm:   optFloat(sr, "start_range_km"),
		RangeEndKm:     optFloat(sr, "end_range_km"),
		OutsideTempC:   optFloat(sr, "outside_temp_c"),
		AvgSpeedKm:     optFloat(sr, "speed_avg_km"),
		MaxSpeedKm:     optFloat(sr, "speed_max_km"),
		PowerMaxKW:     optFloat(sr, "power_max"),
		EfficiencyWhKm: optFloat(sr, "efficiency"),
		ConsumptionKWh: optFloat(sr, "consumption_kWh"),
	}

	elevSQL := fmt.Sprintf(`
        WITH height AS (
            SELECT elevation - LAG(elevation) OVER (ORDER BY date ASC, id ASC) AS diff
            FROM positions WHERE car_id = 1 AND drive_id = %d
        )
        SELECT
            ROUND(SUM(CASE WHEN diff > 0 THEN diff WHEN diff IS NOT NULL THEN 0 END)::numeric, 0) AS "UP",
            ROUND(SUM(CASE WHEN diff < 0 THEN -diff WHEN diff IS NOT NULL THEN 0 END)::numeric, 0) AS "DOWN"
        FROM height
	`, driveID)
	recSQL := fmt.Sprintf(`
        WITH data AS (
            SELECT power, extract(epoch FROM date - LAG(date) OVER (ORDER BY date ASC, id ASC)) AS seconds
            FROM positions WHERE car_id = 1 AND drive_id = %d
        )
        SELECT SUM(CASE WHEN power < 0 THEN -power * seconds / 3600.0 ELSE 0 END) AS recovered_kwh
        FROM data WHERE seconds > 0 AND seconds < 1.5
	`, driveID)
	curveSQL := fmt.Sprintf(`
        SELECT round(extract(epoch FROM date) * 1000) AS time,
            speed AS speed_kmh, power, battery_level
        FROM positions WHERE car_id = 1 AND drive_id = %d
        ORDER BY date ASC, id ASC
	`, driveID)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	recordErr := func(e error) {
		if e == nil {
			return
		}
		mu.Lock()
		if firstErr == nil {
			firstErr = e
		}
		mu.Unlock()
	}

	wg.Add(3)
	go func() {
		defer wg.Done()
		r, e := c.Query(ctx, elevSQL)
		if e != nil {
			recordErr(e)
			return
		}
		if len(r.Data) > 0 {
			mu.Lock()
			stats.ElevationUpM = optFloat(r.Data[0], "UP")
			stats.ElevationDownM = optFloat(r.Data[0], "DOWN")
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		r, e := c.Query(ctx, recSQL)
		if e != nil {
			recordErr(e)
			return
		}
		if len(r.Data) > 0 {
			mu.Lock()
			stats.RecoveredKWh = optFloat(r.Data[0], "recovered_kwh")
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		r, e := c.Query(ctx, curveSQL)
		if e != nil {
			recordErr(e)
			return
		}
		pts := make([]TripCurvePoint, 0, len(r.Data))
		for _, row := range r.Data {
			ts, ok := row.Int64("time")
			if !ok {
				continue
			}
			pts = append(pts, TripCurvePoint{
				TimeMs:  ts,
				Speed:   optFloat(row, "speed_kmh"),
				Power:   optFloat(row, "power"),
				Battery: optFloat(row, "battery_level"),
			})
		}
		mu.Lock()
		stats.Curve = pts
		mu.Unlock()
	}()
	wg.Wait()
	return stats, firstErr
}

// FetchTripReport loads monthly KPI metrics and per-day calendar details for year/month.
func (c *Client) FetchTripReport(ctx context.Context, year, month int) (TripReportStats, []CalendarDayDetail, error) {
	loc := time.Local
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339Nano)
	end := time.Date(year, time.Month(month)+1, 1, 0, 0, 0, 0, loc).UTC().Format(time.RFC3339Nano)

	statsSQL := fmt.Sprintf(`
        WITH monthly_drives AS (
            SELECT COUNT(*) AS trips,
                SUM(convert_km(distance::numeric, 'km')) AS total_mileage,
                SUM(duration_min) AS total_driving_time_min,
                AVG(CASE WHEN is_sufficiently_precise AND distance > 0
                    THEN (range_diff * car_efficiency) / NULLIF(distance, 0) * 1000
                END) AS avg_energy_consumption,
                SUM(range_diff * car_efficiency) AS total_consumption_kwh
            FROM (
                SELECT drives.distance, drives.duration_min, cars.efficiency AS car_efficiency,
                    duration_min > 1 AND distance > 1 AND (
                        start_position.usable_battery_level IS NULL OR
                        end_position.usable_battery_level IS NULL OR
                        (end_position.battery_level - end_position.usable_battery_level) = 0
                    ) AS is_sufficiently_precise,
                    NULLIF(GREATEST(start_rated_range_km - end_rated_range_km, 0), 0) AS range_diff
                FROM drives
                LEFT JOIN positions start_position ON start_position_id = start_position.id
                LEFT JOIN positions end_position ON end_position_id = end_position.id
                LEFT JOIN cars ON cars.id = drives.car_id
                WHERE drives.car_id = 1
                    AND start_date >= '%s' AND start_date < '%s'
                    AND convert_km(distance::numeric, 'km') >= 0
            ) drive_stats
        ), monthly_charges AS (
            SELECT COUNT(*) AS charges, SUM(charge_energy_added) AS total_charged,
                SUM(charge_energy_used) AS total_energy_used, SUM(COALESCE(cost, 0)) AS total_cost
            FROM charging_processes
            WHERE car_id = 1 AND start_date >= '%s' AND start_date < '%s'
                AND (charge_energy_added IS NULL OR charge_energy_added > 0)
        ), activities AS (
            SELECT id, 'drive' AS kind, start_date, end_date,
                start_rated_range_km AS start_range, end_rated_range_km AS end_range
            FROM drives WHERE car_id = 1 AND start_date < '%s'
            UNION ALL
            SELECT id, 'charge' AS kind, start_date, end_date,
                start_rated_range_km AS start_range, end_rated_range_km AS end_range
            FROM charging_processes WHERE car_id = 1 AND start_date < '%s'
        ), first_position AS (
            SELECT id, date, rated_battery_range_km FROM positions
            WHERE car_id = 1 AND date < '%s' AND rated_battery_range_km IS NOT NULL
            ORDER BY date, id LIMIT 1
        ), activity_boundaries AS (
            SELECT * FROM activities
            UNION ALL
            SELECT p.id, 'position', p.date, p.date, p.rated_battery_range_km, p.rated_battery_range_km
            FROM first_position p
            WHERE NOT EXISTS (SELECT 1 FROM activities a WHERE a.start_date <= p.date)
        ), activity_extents AS (
            SELECT *, MAX(end_date) OVER (
                ORDER BY start_date, kind, id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
            ) AS previous_end
            FROM activity_boundaries
        ), activity_timeline AS (
            SELECT end_date AS parked_at, end_range AS parked_range,
                LEAD(start_date) OVER activity_order AS next_activity_at,
                LEAD(start_range) OVER activity_order AS next_activity_range
            FROM activity_extents
            WHERE end_date IS NULL OR previous_end IS NULL OR end_date > previous_end
            WINDOW activity_order AS (ORDER BY start_date, kind, id)
        ), parking_intervals AS (
            SELECT * FROM activity_timeline
            WHERE parked_at IS NOT NULL AND parked_at < '%s'
                AND (next_activity_at IS NULL OR next_activity_at > '%s')
                AND (next_activity_at IS NULL OR next_activity_at > parked_at)
        ), parking_samples AS (
            SELECT
                CASE WHEN parked_at >= '%s' THEN parked_range ELSE first_sample.rated_battery_range_km END AS start_range,
                CASE WHEN next_activity_at IS NOT NULL THEN next_activity_range ELSE last_sample.rated_battery_range_km END AS end_range
            FROM parking_intervals t
            LEFT JOIN LATERAL (
                SELECT p.rated_battery_range_km FROM positions p
                WHERE p.car_id = 1 AND t.parked_at < '%s' AND p.date >= '%s'
                    AND p.date < COALESCE(t.next_activity_at, '%s') AND p.rated_battery_range_km IS NOT NULL
                ORDER BY p.date, p.id LIMIT 1
            ) first_sample ON TRUE
            LEFT JOIN LATERAL (
                SELECT p.rated_battery_range_km FROM positions p
                WHERE p.car_id = 1 AND t.next_activity_at IS NULL
                    AND p.date >= GREATEST(t.parked_at, '%s') AND p.date < '%s' AND p.rated_battery_range_km IS NOT NULL
                ORDER BY p.date DESC, p.id DESC LIMIT 1
            ) last_sample ON TRUE
        ), monthly_parking AS (
            SELECT SUM(GREATEST(s.start_range - s.end_range, 0) * c.efficiency) AS consumption
            FROM parking_samples s JOIN cars c ON c.id = 1
            WHERE s.start_range IS NOT NULL AND s.end_range IS NOT NULL
        )
        SELECT md.trips, COALESCE(md.total_mileage, 0) AS mileage,
            COALESCE(md.total_driving_time_min / 60.0, 0) AS driving_time_hours,
            COALESCE(md.avg_energy_consumption, 0) AS energy_consumption,
            COALESCE(mc.charges, 0) AS charges, COALESCE(mc.total_charged, 0) AS charged,
            COALESCE(md.total_consumption_kwh, 0) AS drive_consumption,
            COALESCE(mp.consumption, 0) AS park_consumption,
            COALESCE(md.total_consumption_kwh, 0) + COALESCE(mp.consumption, 0) AS total_consumption
        FROM monthly_drives md CROSS JOIN monthly_charges mc CROSS JOIN monthly_parking mp
	`, start, end, start, end, end, end, end, end, start, start, start, start, end, start, end)

	calSQL := fmt.Sprintf(`
        WITH daily_drives AS (
            SELECT EXTRACT(DAY FROM start_date AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai') AS day,
                COUNT(*) AS trips, SUM(convert_km(distance::numeric, 'km')) AS mileage
            FROM drives
            WHERE car_id = 1 AND start_date >= '%s' AND start_date < '%s' AND convert_km(distance::numeric, 'km') >= 0
            GROUP BY EXTRACT(DAY FROM start_date AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai')
        ), daily_charges AS (
            SELECT EXTRACT(DAY FROM start_date AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai') AS day,
                COUNT(*) AS charge_count
            FROM charging_processes
            WHERE car_id = 1 AND start_date >= '%s' AND start_date < '%s'
                AND (charge_energy_added IS NULL OR charge_energy_added > 0)
            GROUP BY EXTRACT(DAY FROM start_date AT TIME ZONE 'UTC' AT TIME ZONE 'Asia/Shanghai')
        )
        SELECT COALESCE(dd.day, dc.day) AS day, COALESCE(dd.trips, 0) AS trips,
            COALESCE(dd.mileage, 0) AS mileage, COALESCE(dc.charge_count, 0) AS charge_count
        FROM daily_drives dd FULL OUTER JOIN daily_charges dc ON dd.day = dc.day
        ORDER BY day
	`, start, end, start, end)

	var stats TripReportStats
	var days []CalendarDayDetail
	var err1, err2 error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := c.Query(ctx, statsSQL)
		if err != nil {
			err1 = err
			return
		}
		if len(res.Data) > 0 {
			r := res.Data[0]
			trips, _ := r.Int64("trips")
			charges, _ := r.Int64("charges")
			mileage, _ := r.Float64("mileage")
			hours, _ := r.Float64("driving_time_hours")
			ec, _ := r.Float64("energy_consumption")
			charged, _ := r.Float64("charged")
			totalC, _ := r.Float64("total_consumption")
			driveC, _ := r.Float64("drive_consumption")
			parkC, _ := r.Float64("park_consumption")
			stats = TripReportStats{
				Trips:             int(trips),
				MileageKm:         math.Round(mileage),
				DriveTimeHours:    math.Round(hours*10) / 10,
				EnergyConsumption: math.Round(ec),
				Charges:           int(charges),
				ChargedKWh:        math.Round(charged*10) / 10,
				TotalConsumption:  math.Round(totalC*100) / 100,
				DriveConsumption:  math.Round(driveC*100) / 100,
				ParkConsumption:   math.Round(parkC*100) / 100,
			}
		}
	}()
	go func() {
		defer wg.Done()
		res, err := c.Query(ctx, calSQL)
		if err != nil {
			err2 = err
			return
		}
		for _, r := range res.Data {
			d, _ := r.Int64("day")
			m, _ := r.Float64("mileage")
			tr, _ := r.Int64("trips")
			cc, _ := r.Int64("charge_count")
			days = append(days, CalendarDayDetail{
				Day:       int(d),
				MileageKm: m,
				HasDrive:  tr > 0,
				HasCharge: cc > 0,
			})
		}
	}()
	wg.Wait()
	if err1 != nil {
		return stats, nil, err1
	}
	if err2 != nil {
		return stats, nil, err2
	}
	return stats, days, nil
}

func (c *Client) queryCharges(ctx context.Context, chargeID *int64, offset, limit int) ([]ChargeRecordItem, error) {
	whereExtra := "AND (cp.charge_energy_added IS NULL OR cp.charge_energy_added > 0)"
	outerFilter := "WHERE (distance >= 0 OR distance IS NULL) AND duration_min >= 0 AND (charge_type IN ('AC', 'DC') OR charge_type IS NULL)"
	limitClause := fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
	if chargeID != nil {
		whereExtra = fmt.Sprintf("AND cp.id = %d", *chargeID)
		outerFilter = ""
		limitClause = ""
	}
	rawSQL := fmt.Sprintf(`
        WITH data AS (
            SELECT
                round(extract(epoch FROM cp.start_date) * 1000) AS start_date_ts,
                round(extract(epoch FROM cp.end_date) * 1000) AS end_date_ts,
                cp.start_date, cp.end_date,
                CONCAT_WS(', ', COALESCE(addresses.name, NULLIF(CONCAT_WS(' ', addresses.road, addresses.house_number), '')), addresses.city) AS address,
                g.name AS geofence_name,
                cp.charge_energy_added, cp.charge_energy_used, cp.duration_min,
                cp.start_battery_level, cp.end_battery_level,
                cp.end_rated_range_km - cp.start_rated_range_km AS range_added,
                cp.id,
                p.odometer - LAG(p.odometer) OVER (ORDER BY cp.start_date, cp.id) AS distance,
                CASE WHEN COUNT(c.id) = 0 THEN NULL
                     WHEN NULLIF(mode() WITHIN GROUP (ORDER BY c.charger_phases), 0) IS NULL THEN 'DC'
                     ELSE 'AC'
                END AS charge_type,
                cp.start_rated_range_km, cp.end_rated_range_km,
                MAX(c.charger_power) AS max_charger_power
            FROM charging_processes cp
            LEFT JOIN charges c ON cp.id = c.charging_process_id
            LEFT JOIN positions p ON p.id = cp.position_id
            LEFT JOIN addresses ON addresses.id = cp.address_id
            LEFT JOIN geofences g ON g.id = cp.geofence_id
            WHERE cp.car_id = 1 %s
            GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, p.odometer, cp.start_rated_range_km, cp.end_rated_range_km
        )
        SELECT start_date_ts, end_date_ts, id,
            COALESCE(geofence_name, address) AS address,
            charge_type, duration_min, charge_energy_added,
            GREATEST(charge_energy_used, charge_energy_added) AS charge_energy_used,
            convert_km(range_added, 'km') AS range_added_km,
            convert_km(start_rated_range_km, 'km') AS start_range_km,
            convert_km(end_rated_range_km, 'km') AS end_range_km,
            start_battery_level, end_battery_level, max_charger_power
        FROM data
        %s
        ORDER BY start_date DESC, id DESC
        %s
	`, whereExtra, outerFilter, limitClause)

	res, err := c.Query(ctx, rawSQL)
	if err != nil {
		return nil, err
	}
	items := make([]ChargeRecordItem, 0, len(res.Data))
	for _, r := range res.Data {
		id, _ := r.Int64("id")
		items = append(items, ChargeRecordItem{
			ID:           id,
			Location:     r.String("address"),
			ChargeType:   r.String("charge_type"),
			StartMs:      optInt64(r, "start_date_ts"),
			EndMs:        optInt64(r, "end_date_ts"),
			EnergyAdded:  optFloat(r, "charge_energy_added"),
			EnergyUsed:   optFloat(r, "charge_energy_used"),
			DurationMin:  optFloat(r, "duration_min"),
			BatteryStart: optFloat(r, "start_battery_level"),
			BatteryEnd:   optFloat(r, "end_battery_level"),
			RangeAddedKm: optFloat(r, "range_added_km"),
			StartRangeKm: optFloat(r, "start_range_km"),
			EndRangeKm:   optFloat(r, "end_range_km"),
			MaxPowerKW:   optFloat(r, "max_charger_power"),
		})
	}
	return items, nil
}

// FetchChargeRecords fetches paginated charging sessions.
func (c *Client) FetchChargeRecords(ctx context.Context, offset, limit int) ([]ChargeRecordItem, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return c.queryCharges(ctx, nil, offset, limit)
}

// FetchChargeDetails loads one charging session and its sample curve.
func (c *Client) FetchChargeDetails(ctx context.Context, chargeID int64) (*ChargeDetails, error) {
	if chargeID <= 0 {
		return nil, errors.New("无效的充电记录编号")
	}
	summaries, err := c.queryCharges(ctx, &chargeID, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(summaries) == 0 {
		return nil, nil
	}
	curveSQL := fmt.Sprintf(`
        SELECT round(extract(epoch FROM c.date) * 1000) AS timestamp,
            c.battery_level, c.charger_power,
            convert_km(c.rated_battery_range_km, 'km') AS range_km
        FROM charges c
        JOIN charging_processes p ON p.id = c.charging_process_id
        WHERE p.car_id = 1 AND c.charging_process_id = %d
        ORDER BY c.date ASC, c.id ASC
	`, chargeID)
	res, err := c.Query(ctx, curveSQL)
	if err != nil {
		return nil, err
	}
	curve := make([]ChargeCurvePoint, 0, len(res.Data))
	for _, r := range res.Data {
		ts, ok := r.Int64("timestamp")
		if !ok {
			continue
		}
		curve = append(curve, ChargeCurvePoint{
			TimeMs:  ts,
			Power:   optFloat(r, "charger_power"),
			Battery: optFloat(r, "battery_level"),
			RangeKm: optFloat(r, "range_km"),
		})
	}
	return &ChargeDetails{
		Summary: summaries[0],
		Curve:   curve,
	}, nil
}

// FetchParkRecords fetches paginated parking sessions.
func (c *Client) FetchParkRecords(ctx context.Context, offset, limit int) ([]ParkRecordItem, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rawSQL := fmt.Sprintf(`
        WITH activities AS (
            SELECT d.id, 'drive' AS kind, d.start_date, d.end_date,
                d.start_rated_range_km AS start_range, d.end_rated_range_km AS end_range,
                sp.battery_level AS start_battery, ep.battery_level AS end_battery,
                d.end_address_id AS address_id, d.end_geofence_id AS geofence_id
            FROM drives d
            LEFT JOIN positions sp ON sp.id = d.start_position_id
            LEFT JOIN positions ep ON ep.id = d.end_position_id
            WHERE d.car_id = 1
            UNION ALL
            SELECT id, 'charge', start_date, end_date,
                start_rated_range_km, end_rated_range_km,
                start_battery_level, end_battery_level, address_id, geofence_id
            FROM charging_processes WHERE car_id = 1
        ), first_position AS (
            SELECT id, date, rated_battery_range_km, battery_level
            FROM positions WHERE car_id = 1 AND rated_battery_range_km IS NOT NULL
            ORDER BY date, id LIMIT 1
        ), activity_boundaries AS (
            SELECT * FROM activities
            UNION ALL
            SELECT p.id, 'position', p.date, p.date, p.rated_battery_range_km, p.rated_battery_range_km,
                p.battery_level, p.battery_level, NULL::integer, NULL::integer
            FROM first_position p
            WHERE NOT EXISTS (SELECT 1 FROM activities a WHERE a.start_date <= p.date)
        ), activity_extents AS (
            SELECT *, MAX(end_date) OVER (
                ORDER BY start_date, kind, id ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
            ) AS previous_end
            FROM activity_boundaries
        ), activity_timeline AS (
            SELECT kind || '-' || id AS id, end_date AS start_date,
                end_range AS start_range, end_battery AS start_battery, address_id, geofence_id,
                LEAD(start_date) OVER activity_order AS next_activity_at,
                LEAD(start_range) OVER activity_order AS next_activity_range,
                LEAD(start_battery) OVER activity_order AS next_activity_battery
            FROM activity_extents
            WHERE end_date IS NULL OR previous_end IS NULL OR end_date > previous_end
            WINDOW activity_order AS (ORDER BY start_date, kind, id)
        ), parking_samples AS (
            SELECT t.id, t.start_date, t.start_range, t.start_battery, t.address_id, t.geofence_id,
                t.next_activity_at IS NULL AS is_ongoing,
                CASE WHEN t.next_activity_at IS NOT NULL THEN t.next_activity_at ELSE p.date END AS end_date,
                CASE WHEN t.next_activity_at IS NOT NULL THEN t.next_activity_range ELSE p.rated_battery_range_km END AS end_range,
                CASE WHEN t.next_activity_at IS NOT NULL THEN t.next_activity_battery ELSE p.battery_level END AS end_battery
            FROM activity_timeline t
            LEFT JOIN LATERAL (
                SELECT date, rated_battery_range_km, battery_level FROM positions
                WHERE car_id = 1 AND t.next_activity_at IS NULL AND date >= t.start_date
                ORDER BY date DESC, id DESC LIMIT 1
            ) p ON TRUE
            WHERE t.start_date IS NOT NULL
        ), recent_parks AS (
            SELECT *, EXTRACT(EPOCH FROM end_date - start_date) AS duration_seconds
            FROM parking_samples
            WHERE end_date > start_date
            ORDER BY start_date DESC, id DESC
            LIMIT %d OFFSET %d
        ), parking_metrics AS (
            SELECT r.*, CASE WHEN start_range IS NOT NULL AND end_range IS NOT NULL
                THEN GREATEST(start_range - end_range, 0) * c.efficiency END AS consumption_kwh
            FROM recent_parks r JOIN cars c ON c.id = 1
        )
        SELECT r.id, ROUND(EXTRACT(EPOCH FROM r.start_date) * 1000) AS start_date_ts,
            ROUND(EXTRACT(EPOCH FROM r.end_date) * 1000) AS end_date_ts,
            r.is_ongoing, r.duration_seconds / 60.0 AS duration_min,
            COALESCE(NULLIF(g.name, ''), NULLIF(CONCAT_WS(', ',
                COALESCE(NULLIF(a.name, ''), NULLIF(CONCAT_WS(' ', a.road, a.house_number), '')),
                a.city), '')) AS address,
            r.start_battery AS start_battery_level, r.end_battery AS end_battery_level,
            convert_km(r.start_range::numeric, 'km') AS start_range_km,
            convert_km(r.end_range::numeric, 'km') AS end_range_km,
            r.consumption_kwh, r.consumption_kwh * 3600000 / r.duration_seconds AS power_w,
            CASE WHEN sleep.covered_seconds > 0
                THEN COALESCE(sleep.standby_seconds, 0) * 100.0 / r.duration_seconds END AS sleep_ratio,
            sleep.covered_seconds < r.duration_seconds AS sleep_incomplete
        FROM parking_metrics r
        LEFT JOIN addresses a ON a.id = r.address_id
        LEFT JOIN geofences g ON g.id = r.geofence_id
        LEFT JOIN LATERAL (
            SELECT SUM(EXTRACT(EPOCH FROM LEAST(COALESCE(s.end_date, r.end_date), r.end_date) - GREATEST(s.start_date, r.start_date))) AS covered_seconds,
                SUM(EXTRACT(EPOCH FROM LEAST(COALESCE(s.end_date, r.end_date), r.end_date) - GREATEST(s.start_date, r.start_date))) FILTER (WHERE s.state IN ('asleep', 'offline')) AS standby_seconds
            FROM states s
            WHERE s.car_id = 1 AND s.start_date < r.end_date AND (s.end_date IS NULL OR s.end_date > r.start_date)
        ) sleep ON TRUE
        ORDER BY r.start_date DESC, r.id DESC
	`, limit, offset)

	res, err := c.Query(ctx, rawSQL)
	if err != nil {
		return nil, err
	}
	items := make([]ParkRecordItem, 0, len(res.Data))
	for _, r := range res.Data {
		items = append(items, ParkRecordItem{
			ID:              r.String("id"),
			StartMs:         optInt64(r, "start_date_ts"),
			EndMs:           optInt64(r, "end_date_ts"),
			IsOngoing:       r.Bool("is_ongoing"),
			DurationMin:     optFloat(r, "duration_min"),
			Address:         r.String("address"),
			BatteryStart:    optFloat(r, "start_battery_level"),
			BatteryEnd:      optFloat(r, "end_battery_level"),
			RangeStartKm:    optFloat(r, "start_range_km"),
			RangeEndKm:      optFloat(r, "end_range_km"),
			ConsumptionKWh:  optFloat(r, "consumption_kwh"),
			PowerW:          optFloat(r, "power_w"),
			SleepRatio:      optFloat(r, "sleep_ratio"),
			SleepIncomplete: r.Bool("sleep_incomplete"),
		})
	}
	return items, nil
}

// FetchTirePressureRecords returns the last 3 drives' 5th complete TPMS sample in the past 30 days.
func (c *Client) FetchTirePressureRecords(ctx context.Context) ([]TirePressureSample, error) {
	now := time.Now().UTC()
	start := now.Add(-30 * 24 * time.Hour)
	rawSQL := fmt.Sprintf(`
        WITH ps AS (
            SELECT drive_id, date,
                ROW_NUMBER() OVER (PARTITION BY drive_id ORDER BY date ASC, id ASC) AS seqnum,
                tpms_pressure_fl AS front_left,
                tpms_pressure_fr AS front_right,
                tpms_pressure_rl AS rear_left,
                tpms_pressure_rr AS rear_right
            FROM positions
            WHERE date BETWEEN '%s' AND '%s'
                AND tpms_pressure_fl IS NOT NULL
                AND tpms_pressure_fr IS NOT NULL
                AND tpms_pressure_rl IS NOT NULL
                AND tpms_pressure_rr IS NOT NULL
                AND drive_id IS NOT NULL
                AND car_id = 1
        )
        SELECT drive_id, ROUND(EXTRACT(EPOCH FROM date) * 1000) AS date_ts,
            front_left, front_right, rear_left, rear_right
        FROM ps
        WHERE seqnum = 5
        ORDER BY drive_id DESC
        LIMIT 3
	`, start.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))

	res, err := c.Query(ctx, rawSQL)
	if err != nil {
		return nil, err
	}
	out := make([]TirePressureSample, 0, len(res.Data))
	for _, r := range res.Data {
		id, _ := r.Int64("drive_id")
		out = append(out, TirePressureSample{
			DriveID:    id,
			DateMs:     optInt64(r, "date_ts"),
			FrontLeft:  optFloat(r, "front_left"),
			FrontRight: optFloat(r, "front_right"),
			RearLeft:   optFloat(r, "rear_left"),
			RearRight:  optFloat(r, "rear_right"),
		})
	}
	return out, nil
}
