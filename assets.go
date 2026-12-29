package main

import (
	"embed"
	"path"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

//go:embed assets/svg
var svgAssetsFS embed.FS

var svgCache sync.Map // string -> *core.SVG

// assetSVG loads and caches an embedded Temate SVG icon under assets/svg/<rel>.
func assetSVG(rel string) *core.SVG {
	if cached, ok := svgCache.Load(rel); ok {
		return cached.(*core.SVG)
	}
	raw, err := svgAssetsFS.ReadFile(path.Join("assets/svg", rel))
	if err != nil {
		return nil
	}
	parsed, err := core.ParseSVG(raw)
	if err != nil {
		return nil
	}
	actual, _ := svgCache.LoadOrStore(rel, parsed)
	return actual.(*core.SVG)
}

// svgIcon renders an embedded Temate vector SVG in its exact authored colors.
func svgIcon(rel string, w, h core.Points) core.Node {
	return core.SVGView{
		SVG: assetSVG(rel),
		Style: core.Style{
			Width:  core.Pt(w),
			Height: core.Pt(h),
		},
	}
}

// Inline SVGs matching DashcamTelemetry.vue (turn signals & rotating steering wheel).
var (
	inlineTurnLeftSVG = mustParseInlineSVG(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M10 6.2C10 5.3 9.3 5 8.7 5.6L3 11.3C2.6 11.7 2.6 12.3 3 12.7L8.7 18.4C9.3 19 10 18.7 10 17.8V15H19.5C20.3 15 21 14.3 21 13.5V10.5C21 9.7 20.3 9 19.5 9H10Z"/></svg>`)
	inlineTurnRightSVG = mustParseInlineSVG(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M14 6.2C14 5.3 14.7 5 15.3 5.6L21 11.3C21.4 11.7 21.4 12.3 21 12.7L15.3 18.4C14.7 19 14 18.7 14 17.8V15H4.5C3.7 15 3 14.3 3 13.5V10.5C3 9.7 3.7 9 4.5 9H14Z"/></svg>`)
	inlineSteeringWheelSVG = mustParseInlineSVG(`<svg viewBox="0 0 48 48" xmlns="http://www.w3.org/2000/svg"><path fill="currentColor" fill-rule="evenodd" d="M24 2a22 22 0 1 0 0 44 22 22 0 0 0 0-44ZM8 16C10.9 9.9 17 6 24 6s13.1 3.9 16 10H8Zm20 8a4 4 0 1 0-8 0 4 4 0 0 0 8 0ZM8.4 26.8c-1.6 1-.3 6.2 3.1 9.9 2.2 2.5 4.8 3.4 6.2 2s-.5-5.5-3.3-8.7c-2.5-2.9-4.5-4.2-6-3.2Zm31.2 0c1.6 1 .3 6.2-3.1 9.9-2.2 2.5-4.8 3.4-6.2 2s.5-5.5 3.3-8.7c2.5-2.9 4.5-4.2 6-3.2Z"/></svg>`)
	inlineBrakeSVG = mustParseInlineSVG(`<svg viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><circle cx="12" cy="12" r="7" fill="none" stroke="currentColor" stroke-width="2"/><path fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" d="M4.5 7.5A9.5 9.5 0 0 0 4.5 16.5M19.5 7.5A9.5 9.5 0 0 1 19.5 16.5M12 8.5V12.5M12 15.5H12.01"/></svg>`)
)

func mustParseInlineSVG(src string) *core.SVG {
	s, err := core.ParseSVG([]byte(src))
	if err != nil {
		panic(err)
	}
	return s
}
