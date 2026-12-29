package main

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"temate/internal/teslamate"
)

func TestEmbeddedCarAssetsDecode(t *testing.T) {
	variants := []carVariant{
		variantM3Legacy,
		variantM3Highland,
		variantMYLegacy,
		variantMYJuniper,
		variantMS,
		variantMX,
		variantCT,
	}
	for _, v := range variants {
		raw, err := carAssetsFS.ReadFile("assets/cars/" + string(v) + ".png")
		if err != nil {
			t.Fatalf("missing embedded car asset %s: %v", v, err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("invalid PNG %s: %v", v, err)
		}
		if img.Bounds().Dx() < 200 || img.Bounds().Dy() < 100 {
			t.Fatalf("unexpected dimensions for %s: %v", v, img.Bounds())
		}
	}
}

func TestResolveCarVariantAndCompositorSpec(t *testing.T) {
	cases := []struct {
		name      string
		info      teslamate.CarInfo
		wantVar   carVariant
		wantOpt   string
	}{
		{
			name:    "Model 3 Legacy Pearl White",
			info:    teslamate.CarInfo{Model: "3", ExteriorColor: "PearlWhite", WheelType: "Pinwheel18", VIN: "LRW3E7EA1PC123456"},
			wantVar: variantM3Legacy,
			wantOpt: "%24PPSW",
		},
		{
			name:    "Model 3 Highland Stealth Grey by VIN year",
			info:    teslamate.CarInfo{Model: "3", ExteriorColor: "StealthGrey", WheelType: "Photon18", VIN: "LRW3E7EA1RC123456"},
			wantVar: variantM3Highland,
			wantOpt: "%24PN01",
		},
		{
			name:    "Model Y Legacy Solid Black Induction",
			info:    teslamate.CarInfo{Model: "Y", ExteriorColor: "SolidBlack", WheelType: "Induction20Black", VIN: "LRWYGCFS5PC123456"},
			wantVar: variantMYLegacy,
			wantOpt: "%24WY20P",
		},
		{
			name:    "Model Y Juniper Glacier Blue Crossflow",
			info:    teslamate.CarInfo{Model: "Y", ExteriorColor: "GlacierBlue", WheelType: "Crossflow19", VIN: "LRWYGCFS5SC123456"},
			wantVar: variantMYJuniper,
			wantOpt: "%24PB01",
		},
		{
			name:    "Model S Ultra Red",
			info:    teslamate.CarInfo{Model: "S", ExteriorColor: "UltraRed", WheelType: "Tempest19"},
			wantVar: variantMS,
			wantOpt: "%24PR01",
		},
		{
			name:    "Model X Deep Blue",
			info:    teslamate.CarInfo{Model: "X", ExteriorColor: "DeepBlue", WheelType: "Cyberstream20"},
			wantVar: variantMX,
			wantOpt: "%24PPSB",
		},
		{
			name:    "Cybertruck",
			info:    teslamate.CarInfo{Model: "Cybertruck"},
			wantVar: variantCT,
			wantOpt: "%24MTC01",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveCarVariant(tc.info); got != tc.wantVar {
				t.Fatalf("resolveCarVariant(%+v) = %s, want %s", tc.info, got, tc.wantVar)
			}
			_, urls := compositorSpec(tc.info)
			if len(urls) == 0 {
				t.Fatalf("no compositor URLs generated")
			}
			if !strings.Contains(urls[0], tc.wantOpt) {
				t.Fatalf("compositor URL %q does not contain %q", urls[0], tc.wantOpt)
			}
		})
	}
}
