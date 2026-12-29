package main

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestAllEmbeddedSVGsParseCleanly(t *testing.T) {
	count := 0
	err := fs.WalkDir(svgAssetsFS, "assets/svg", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".svg") {
			return nil
		}
		count++
		raw, err := svgAssetsFS.ReadFile(p)
		if err != nil {
			t.Errorf("read %s: %v", p, err)
			return nil
		}
		parsed, err := core.ParseSVG(raw)
		if err != nil {
			t.Errorf("ParseSVG(%s) failed: %v", p, err)
			return nil
		}
		w, h := parsed.Size()
		if w <= 0 || h <= 0 {
			t.Errorf("ParseSVG(%s) zero size: %vx%v", p, w, h)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 50 {
		t.Fatalf("expected >=50 SVGs, parsed %d", count)
	}
}
