package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"temate/internal/teslamate"
)

//go:embed assets/cars/*.png
var carAssetsFS embed.FS

type carVariant string

const (
	variantM3Legacy   carVariant = "m3_legacy"
	variantM3Highland carVariant = "m3_highland"
	variantMYLegacy   carVariant = "my_legacy"
	variantMYJuniper  carVariant = "my_juniper"
	variantMS         carVariant = "ms"
	variantMX         carVariant = "mx"
	variantCT         carVariant = "ct"
)

// vinModelYear extracts the model year from a standard 17-character Tesla VIN (10th char).
func vinModelYear(vin string) int {
	v := strings.ToUpper(strings.TrimSpace(vin))
	if len(v) < 10 {
		return 0
	}
	switch v[9] {
	case 'J':
		return 2018
	case 'K':
		return 2019
	case 'L':
		return 2020
	case 'M':
		return 2021
	case 'N':
		return 2022
	case 'P':
		return 2023
	case 'R':
		return 2024
	case 'S':
		return 2025
	case 'T':
		return 2026
	case 'V':
		return 2027
	case 'W':
		return 2028
	case 'X':
		return 2029
	case 'Y':
		return 2030
	default:
		return 0
	}
}

// resolveCarVariant classifies TeslaMate's cars row into a concrete Tesla silhouette & facelift.
func resolveCarVariant(info teslamate.CarInfo) carVariant {
	model := strings.ToUpper(strings.TrimSpace(info.Model))
	wheel := strings.ToLower(strings.TrimSpace(info.WheelType))
	color := strings.ToLower(strings.TrimSpace(info.ExteriorColor))
	year := vinModelYear(info.VIN)

	// Infer model from VIN 4th char if cars.model is empty.
	if model == "" && len(info.VIN) >= 4 {
		switch strings.ToUpper(info.VIN)[3] {
		case '3':
			model = "3"
		case 'Y':
			model = "Y"
		case 'S':
			model = "S"
		case 'X':
			model = "X"
		case 'C':
			model = "C"
		}
	}

	switch {
	case strings.Contains(model, "CYBER") || model == "C" || model == "CT":
		return variantCT
	case model == "S" || strings.Contains(model, "MODEL S"):
		return variantMS
	case model == "X" || strings.Contains(model, "MODEL X"):
		return variantMX
	case model == "3" || strings.Contains(model, "MODEL 3"):
		if strings.Contains(wheel, "glider") ||
			strings.Contains(wheel, "photon") ||
			strings.Contains(wheel, "nova") ||
			strings.Contains(wheel, "warp") ||
			strings.Contains(color, "stealth") ||
			strings.Contains(color, "ultrared") ||
			strings.Contains(color, "quicksilver") ||
			year >= 2024 {
			return variantM3Highland
		}
		return variantM3Legacy
	case model == "Y" || strings.Contains(model, "MODEL Y"):
		if strings.Contains(wheel, "crossflow") ||
			strings.Contains(wheel, "helix") ||
			strings.Contains(color, "glacier") ||
			strings.Contains(color, "diamond") ||
			year >= 2025 {
			return variantMYJuniper
		}
		return variantMYLegacy
	default:
		return variantMYLegacy
	}
}

// mapPaintCode converts TeslaMate exterior_color into a compositor paint code supported by variant.
func mapPaintCode(v carVariant, exteriorColor string) string {
	c := strings.ToLower(strings.TrimSpace(exteriorColor))
	c = strings.ReplaceAll(c, " ", "")
	c = strings.ReplaceAll(c, "_", "")
	c = strings.ReplaceAll(c, "-", "")

	isWhite := strings.Contains(c, "white") || c == "ppsw"
	isDiamondBlack := strings.Contains(c, "diamondblack") || c == "px02"
	isBlack := strings.Contains(c, "black") || c == "pbsb"
	isGlacierBlue := strings.Contains(c, "glacier") || c == "pb01"
	isBlue := strings.Contains(c, "blue") || c == "ppsb"
	isUltraRed := strings.Contains(c, "ultrared") || strings.Contains(c, "cherry") || c == "pr01" || c == "pr00"
	isRed := strings.Contains(c, "red") || c == "ppmr"
	isQuicksilver := strings.Contains(c, "quicksilver") || strings.Contains(c, "lunarsilver") || c == "pn00"
	isStealthGrey := strings.Contains(c, "stealth") || c == "pn01"
	isGrey := strings.Contains(c, "silver") || strings.Contains(c, "grey") || strings.Contains(c, "gray") || c == "pmng"

	switch v {
	case variantM3Highland:
		switch {
		case isWhite:
			return "PPSW"
		case isDiamondBlack:
			return "PX02"
		case isBlack:
			return "PBSB"
		case isBlue:
			return "PPSB"
		case isUltraRed || isRed:
			return "PR01"
		case isQuicksilver:
			return "PN00"
		case isStealthGrey || isGrey:
			return "PN01"
		default:
			return "PPSW"
		}
	case variantMYJuniper:
		switch {
		case isWhite:
			return "PPSW"
		case isDiamondBlack:
			return "PX02"
		case isBlack:
			return "PBSB"
		case isGlacierBlue:
			return "PB01"
		case isBlue:
			return "PPSB"
		case isUltraRed || isRed:
			return "PR01"
		case isQuicksilver:
			return "PN00"
		case isStealthGrey || isGrey:
			return "PN01"
		default:
			return "PPSW"
		}
	case variantMS:
		switch {
		case isWhite:
			return "PPSW"
		case isDiamondBlack || isBlack:
			return "PBSB"
		case isBlue:
			return "PPSB"
		case isUltraRed:
			return "PR01"
		case isRed:
			return "PPMR"
		case isStealthGrey:
			return "PN01"
		case isQuicksilver || isGrey:
			return "PMNG"
		default:
			return "PPSW"
		}
	case variantMX:
		switch {
		case isWhite:
			return "PPSW"
		case isDiamondBlack || isBlack:
			return "PBSB"
		case isBlue:
			return "PPSB"
		case isUltraRed || isRed:
			return "PR01"
		case isStealthGrey:
			return "PN01"
		case isQuicksilver || isGrey:
			return "PMNG"
		default:
			return "PPSW"
		}
	default: // variantM3Legacy, variantMYLegacy
		switch {
		case isWhite:
			return "PPSW"
		case isDiamondBlack || isBlack:
			return "PBSB"
		case isBlue:
			return "PPSB"
		case isUltraRed || isRed:
			return "PPMR"
		case isQuicksilver || isStealthGrey || isGrey:
			return "PMNG"
		default:
			return "PPSW"
		}
	}
}

// mapWheelCode converts TeslaMate wheel_type into a compositor wheel option code supported by variant.
func mapWheelCode(v carVariant, wheelType string) string {
	w := strings.ToLower(strings.TrimSpace(wheelType))
	switch v {
	case variantM3Highland:
		if strings.Contains(w, "nova") || strings.Contains(w, "19") {
			return "W39G"
		}
		return "W38A"
	case variantM3Legacy:
		switch {
		case strings.Contains(w, "uberturbine") || strings.Contains(w, "20") || strings.Contains(w, "perf"):
			return "W32P"
		case strings.Contains(w, "stiletto") || strings.Contains(w, "sport") || strings.Contains(w, "19"):
			return "W39B"
		default:
			return "W40B"
		}
	case variantMYJuniper:
		if strings.Contains(w, "helix") || strings.Contains(w, "20") {
			return "WY20A"
		}
		return "WY19P"
	case variantMYLegacy:
		switch {
		case strings.Contains(w, "uberturbine") || strings.Contains(w, "21"):
			return "WY21P"
		case strings.Contains(w, "induction") || strings.Contains(w, "20"):
			return "WY20P"
		default:
			return "WY19B"
		}
	case variantMS:
		if strings.Contains(w, "arachnid") || strings.Contains(w, "21") {
			return "WS10"
		}
		return "WS90"
	case variantMX:
		if strings.Contains(w, "turbine") || strings.Contains(w, "22") {
			return "WX20"
		}
		return "WX00"
	default:
		return "WH0A"
	}
}

func buildCompositorURL(model, view string, opts ...string) string {
	prefixed := make([]string, 0, len(opts))
	for _, o := range opts {
		if o == "" {
			continue
		}
		if !strings.HasPrefix(o, "$") {
			o = "$" + o
		}
		prefixed = append(prefixed, o)
	}
	q := url.Values{}
	q.Set("context", "design_studio_2")
	q.Set("options", strings.Join(prefixed, ","))
	q.Set("view", view)
	q.Set("model", model)
	q.Set("size", "800")
	q.Set("bkba_opt", "1")
	return "https://static-assets.tesla.com/configurator/compositor?" + q.Encode()
}

// compositorSpec returns a deterministic cache key and prioritized compositor URLs for info.
func compositorSpec(info teslamate.CarInfo) (cacheKey string, urls []string) {
	v := resolveCarVariant(info)
	if v == variantCT {
		return "ct_default", []string{
			buildCompositorURL("ct", "FRONT34", "MTC01", "WH0A"),
		}
	}
	paint := mapPaintCode(v, info.ExteriorColor)
	wheel := mapWheelCode(v, info.WheelType)
	cacheKey = fmt.Sprintf("%s_%s_%s", v, paint, wheel)

	switch v {
	case variantM3Highland:
		urls = []string{
			buildCompositorURL("m3", "FRONT34", "MT351", paint, wheel, "IPB2"),
			buildCompositorURL("m3", "FRONT34", "MT351", paint, "W38A", "IPB2"),
		}
	case variantM3Legacy:
		urls = []string{
			buildCompositorURL("m3", "STUD_3QTR", paint, wheel),
			buildCompositorURL("m3", "STUD_3QTR", paint, "W40B"),
		}
	case variantMYJuniper:
		urls = []string{
			buildCompositorURL("my", "FRONT34", "MTY52", paint, wheel, "IPB8"),
			buildCompositorURL("my", "FRONT34", "MTY52", paint, "WY19P", "IPB8"),
		}
	case variantMYLegacy:
		// 2024 Legacy Model Y with newer paints (StealthGrey/Quicksilver/UltraRed) uses MTY13+FRONT34.
		rawColor := strings.ToLower(strings.TrimSpace(info.ExteriorColor))
		if strings.Contains(rawColor, "stealth") {
			cacheKey = fmt.Sprintf("%s_PN01_%s", v, wheel)
			urls = append(urls, buildCompositorURL("my", "FRONT34", "MTY13", "PN01", wheel, "INPB0"))
		} else if strings.Contains(rawColor, "quicksilver") {
			cacheKey = fmt.Sprintf("%s_PN00_%s", v, wheel)
			urls = append(urls, buildCompositorURL("my", "FRONT34", "MTY13", "PN00", wheel, "INPB0"))
		} else if strings.Contains(rawColor, "ultrared") {
			cacheKey = fmt.Sprintf("%s_PR01_%s", v, wheel)
			urls = append(urls, buildCompositorURL("my", "FRONT34", "MTY13", "PR01", wheel, "INPB0"))
		}
		urls = append(urls,
			buildCompositorURL("my", "STUD_3QTR", "MTY11", paint, wheel),
			buildCompositorURL("my", "STUD_3QTR", "MTY11", paint, "WY19B"),
		)
	case variantMS:
		urls = []string{
			buildCompositorURL("ms", "FRONT34", "MTS18", paint, wheel, "IBE00"),
			buildCompositorURL("ms", "FRONT34", "MTS18", paint, "WS90", "IBE00"),
		}
	case variantMX:
		urls = []string{
			buildCompositorURL("mx", "FRONT34", "MTX18", paint, wheel, "IBE00"),
			buildCompositorURL("mx", "FRONT34", "MTX18", paint, "WX00", "IBE00"),
		}
	}
	return cacheKey, urls
}

func embeddedCarImage(info teslamate.CarInfo) []byte {
	v := resolveCarVariant(info)
	data, err := carAssetsFS.ReadFile("assets/cars/" + string(v) + ".png")
	if err != nil {
		return nil
	}
	return data
}

func carImageCachePath(cacheKey string) string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "temate", "cars", cacheKey+".png")
}

// loadCachedOrEmbeddedCarImage returns the disk-cached exact color+wheel PNG if available,
// otherwise the embedded local PNG for that model/facelift so the UI renders with zero latency.
func loadCachedOrEmbeddedCarImage(info teslamate.CarInfo) (data []byte, exactCached bool) {
	if info.Empty() {
		return nil, false
	}
	cacheKey, _ := compositorSpec(info)
	if p := carImageCachePath(cacheKey); p != "" {
		if b, err := os.ReadFile(p); err == nil && len(b) > 1024 {
			return b, true
		}
	}
	v := resolveCarVariant(info)
	paint := mapPaintCode(v, info.ExteriorColor)
	wheel := mapWheelCode(v, info.WheelType)
	// If the car matches our embedded Pearl White default wheel render (or Cybertruck), no remote fetch is needed.
	isDefaultEmbedded := v == variantCT || (paint == "PPSW" && (wheel == "W40B" || wheel == "W38A" || wheel == "WY19B" || wheel == "WY19P" || wheel == "WS90" || wheel == "WX00"))
	return embeddedCarImage(info), isDefaultEmbedded
}

// trimCarImage crops transparent padding around a Tesla compositor render and returns its opaque pixel count.
func trimCarImage(src image.Image) (*image.NRGBA, int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	rowHits := make([]int, h)
	colHits := make([]int, w)
	opaqueCount := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, _, _, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a > 0xC000 {
				opaqueCount++
			}
			if a > 0x4000 {
				rowHits[y]++
				colHits[x]++
			}
		}
	}
	minX, maxX := w, -1
	for x, c := range colHits {
		if c >= 4 {
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
		}
	}
	minY, maxY := h, -1
	for y, c := range rowHits {
		if c >= 4 {
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < minX || maxY < minY {
		out := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
		return out, opaqueCount
	}
	padX, padY := 10, 8
	minX = max(0, minX-padX)
	minY = max(0, minY-padY)
	maxX = min(w-1, maxX+padX)
	maxY = min(h-1, maxY+padY)
	rect := image.Rect(0, 0, maxX-minX+1, maxY-minY+1)
	out := image.NewNRGBA(rect)
	draw.Draw(out, rect, src, image.Pt(b.Min.X+minX, b.Min.Y+minY), draw.Src)
	return out, opaqueCount
}

// fetchExactCarImage fetches, validates, trims, and disk-caches the exact paint/wheel Tesla render.
func fetchExactCarImage(ctx context.Context, info teslamate.CarInfo) ([]byte, error) {
	if info.Empty() {
		return nil, errors.New("empty car info")
	}
	cacheKey, urls := compositorSpec(info)
	client := &http.Client{Timeout: 15 * time.Second}

	for _, u := range urls {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(raw) < 4096 {
			continue
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		trimmed, opaqueCount := trimCarImage(img)
		// Reject shadow-only fallback images that lack an opaque vehicle body.
		if opaqueCount < 18000 {
			continue
		}
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, trimmed); err != nil {
			continue
		}
		out := buf.Bytes()
		if p := carImageCachePath(cacheKey); p != "" {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
				tmp := p + ".tmp"
				if os.WriteFile(tmp, out, 0o644) == nil {
					_ = os.Rename(tmp, p)
				}
			}
		}
		return out, nil
	}
	return nil, errors.New("failed to fetch exact compositor image")
}
