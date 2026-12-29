package teslamate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Config holds persisted Grafana connection settings.
type Config struct {
	GrafanaURL     string `json:"grafanaUrl"`
	APIKey         string `json:"apiKey"`
	DatasourceUID  string `json:"datasourceUid"`
	DatasourceType string `json:"datasourceType"`
}

// Valid reports whether the config has all required fields populated.
func (c Config) Valid() bool {
	return strings.TrimSpace(c.GrafanaURL) != "" &&
		strings.TrimSpace(c.APIKey) != "" &&
		strings.TrimSpace(c.DatasourceUID) != "" &&
		strings.TrimSpace(c.DatasourceType) != ""
}

// Datasource identifies the Grafana PostgreSQL datasource.
type Datasource struct {
	UID  string `json:"uid"`
	Type string `json:"type"`
}

// Row is one tabular row returned from Grafana's /api/ds/query frame.
type Row map[string]any

// QueryResult is the parsed response from Grafana.
type QueryResult struct {
	RefID  string
	Status int
	Data   []Row
}

// Client talks to Grafana's datasource API.
type Client struct {
	Config     Config
	HTTPClient *http.Client
}

// NewClient constructs a Grafana client using cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		Config: cfg,
		HTTPClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func normalizeURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// FetchDefaultDatasource validates Grafana credentials and returns the default (or first) datasource.
func FetchDefaultDatasource(ctx context.Context, httpClient *http.Client, grafanaURL, apiKey string) (Datasource, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	base := normalizeURL(grafanaURL)
	if base == "" {
		return Datasource{}, errors.New("Grafana URL 不能为空")
	}
	endpoint := base + "/api/datasources"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Datasource{}, fmt.Errorf("构建请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))

	resp, err := httpClient.Do(req)
	if err != nil {
		return Datasource{}, fmt.Errorf("连接 Grafana 失败 (%s): %w", endpoint, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Datasource{}, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Datasource{}, fmt.Errorf("Grafana API 错误 %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var items []struct {
		UID       string `json:"uid"`
		Type      string `json:"type"`
		IsDefault bool   `json:"isDefault"`
	}
	if err := json.Unmarshal(body, &items); err != nil {
		return Datasource{}, fmt.Errorf("解析数据源列表失败: %w", err)
	}
	if len(items) == 0 {
		return Datasource{}, errors.New("Grafana 未返回任何数据源")
	}
	chosen := items[0]
	for _, it := range items {
		if it.IsDefault {
			chosen = it
			break
		}
	}
	return Datasource{UID: chosen.UID, Type: chosen.Type}, nil
}

type grafanaQueryRequest struct {
	Queries []grafanaQueryItem `json:"queries"`
}

type grafanaQueryItem struct {
	IntervalMs    int64      `json:"intervalMs"`
	Format        string     `json:"format"`
	Datasource    Datasource `json:"datasource"`
	MaxDataPoints int64      `json:"maxDataPoints"`
	RawSQL        string     `json:"rawSql"`
	RefID         string     `json:"refId"`
}

type grafanaQueryResponse struct {
	Results map[string]struct {
		Status int `json:"status"`
		Error  string `json:"error,omitempty"`
		Frames []struct {
			Schema struct {
				RefID  string `json:"refId"`
				Fields []struct {
					Name string `json:"name"`
				} `json:"fields"`
			} `json:"schema"`
			Data struct {
				Values [][]any `json:"values"`
			} `json:"data"`
		} `json:"frames"`
	} `json:"results"`
}

// Query executes a single raw SQL query against Grafana and flattens the first table frame into Rows.
func (c *Client) Query(ctx context.Context, rawSQL string) (QueryResult, error) {
	if !c.Config.Valid() {
		return QueryResult{}, errors.New("尚未配置 Grafana 连接信息")
	}
	endpoint := normalizeURL(c.Config.GrafanaURL) + "/api/ds/query"
	payload := grafanaQueryRequest{
		Queries: []grafanaQueryItem{
			{
				IntervalMs: 1000,
				Format:     "table",
				Datasource: Datasource{
					UID:  c.Config.DatasourceUID,
					Type: c.Config.DatasourceType,
				},
				MaxDataPoints: 1000,
				RawSQL:        rawSQL,
				RefID:         "A",
			},
		},
	}
	reqBytes, err := json.Marshal(payload)
	if err != nil {
		return QueryResult{}, fmt.Errorf("序列化查询失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return QueryResult{}, fmt.Errorf("构建请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Config.APIKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return QueryResult{}, fmt.Errorf("请求 Grafana 失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return QueryResult{}, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return QueryResult{}, fmt.Errorf("Grafana API 错误 %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed grafanaQueryResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return QueryResult{}, fmt.Errorf("解析 Grafana 响应失败: %w", err)
	}
	if len(parsed.Results) == 0 {
		return QueryResult{}, errors.New("响应中没有查询结果")
	}

	refID := "A"
	res, ok := parsed.Results[refID]
	if !ok {
		for k, v := range parsed.Results {
			refID = k
			res = v
			break
		}
	}
	if res.Error != "" {
		return QueryResult{}, fmt.Errorf("查询执行错误: %s", res.Error)
	}
	if len(res.Frames) == 0 {
		return QueryResult{RefID: refID, Status: res.Status}, nil
	}

	frame := res.Frames[0]
	var rows []Row
	if len(frame.Data.Values) > 0 {
		rowCount := len(frame.Data.Values[0])
		rows = make([]Row, 0, rowCount)
		for rowIdx := 0; rowIdx < rowCount; rowIdx++ {
			row := make(Row, len(frame.Schema.Fields))
			for colIdx, field := range frame.Schema.Fields {
				if colIdx < len(frame.Data.Values) && rowIdx < len(frame.Data.Values[colIdx]) {
					row[field.Name] = frame.Data.Values[colIdx][rowIdx]
				} else {
					row[field.Name] = nil
				}
			}
			rows = append(rows, row)
		}
	}
	return QueryResult{
		RefID:  refID,
		Status: res.Status,
		Data:   rows,
	}, nil
}

// Float64 extracts a numeric field from Row.
func (r Row) Float64(key string) (float64, bool) {
	v, ok := r[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// Int64 extracts an integer field from Row.
func (r Row) Int64(key string) (int64, bool) {
	f, ok := r.Float64(key)
	if !ok {
		return 0, false
	}
	return int64(f), true
}

// String extracts a string field from Row.
func (r Row) String(key string) string {
	v, ok := r[key]
	if !ok || v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	default:
		return fmt.Sprint(s)
	}
}

// Bool extracts a boolean field from Row.
func (r Row) Bool(key string) bool {
	v, ok := r[key]
	if !ok || v == nil {
		return false
	}
	switch b := v.(type) {
	case bool:
		return b
	case float64:
		return b != 0
	case string:
		return strings.EqualFold(b, "true") || b == "1"
	default:
		return false
	}
}

// Time parses either a unix-millisecond number or RFC3339 string from Row.
func (r Row) Time(key string) (time.Time, bool) {
	v, ok := r[key]
	if !ok || v == nil {
		return time.Time{}, false
	}
	if ms, ok := r.Float64(key); ok {
		return time.UnixMilli(int64(ms)), true
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}
