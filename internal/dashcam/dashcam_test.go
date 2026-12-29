package dashcam

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"testing"
	"testing/fstest"
)

func TestScanClipsAndCameraSlots(t *testing.T) {
	fsys := fstest.MapFS{
		"RecentClips/2026-10-01_08-15-00-front.mp4":          {Data: make([]byte, 1024)},
		"RecentClips/2026-10-01_08-15-00-back.mp4":           {Data: make([]byte, 1024)},
		"RecentClips/2026-10-01_08-15-00-left_repeater.mp4":  {Data: make([]byte, 1024)},
		"RecentClips/2026-10-01_08-15-00-right_repeater.mp4": {Data: make([]byte, 1024)},
		"RecentClips/2026-10-01_08-15-00-left_pillar.mp4":    {Data: make([]byte, 1024)},
		"RecentClips/._2026-10-01_08-15-00-front.mp4":        {Data: make([]byte, 16)},
		"RecentClips/2026-10-01_08-16-00-front.mp4":          {Data: make([]byte, 2048)},
		"SavedClips/2026-10-02_09-00-00/event.json":          {Data: []byte(`{"city":"Shanghai"}`)},
		"SavedClips/2026-10-02_09-00-00/2026-10-02_09-00-00-front.mp4": {Data: make([]byte, 512)},
	}

	recentDir, ok, err := FindCategoryDir(fsys, ".", "RecentClips")
	if err != nil || !ok || recentDir != "RecentClips" {
		t.Fatalf("FindCategoryDir = %q, %v, %v; want RecentClips, true, nil", recentDir, ok, err)
	}

	clips, err := ScanClips(context.Background(), fsys, "RecentClips", "RecentClips", nil)
	if err != nil {
		t.Fatalf("ScanClips error: %v", err)
	}
	if len(clips) != 2 {
		t.Fatalf("len(clips) = %d, want 2", len(clips))
	}
	// Sorted newest first.
	if clips[0].Time != "08:16:00" || clips[1].Time != "08:15:00" {
		t.Fatalf("unexpected clip order: %+v", clips)
	}
	if !clips[1].HasPillars() {
		t.Fatalf("expected HasPillars() == true")
	}
	mainSlots := CameraSlots(&clips[1], false)
	if mainSlots[0].Video == nil || mainSlots[0].Camera != "front" || mainSlots[2].Camera != "left_repeater" {
		t.Fatalf("unexpected main slots: %+v", mainSlots)
	}
	pillarSlots := CameraSlots(&clips[1], true)
	if pillarSlots[2].Video == nil || pillarSlots[2].Camera != "left_pillar" || pillarSlots[3].Video != nil {
		t.Fatalf("unexpected pillar slots: %+v", pillarSlots)
	}
}

func makeBox(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func makeFullBox(typ string, ver byte, payload []byte) []byte {
	buf := make([]byte, 4+len(payload))
	buf[0] = ver
	copy(buf[4:], payload)
	return makeBox(typ, buf)
}

func encodeVarint(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func appendProtoVarint(dst []byte, field int, v uint64) []byte {
	dst = append(dst, encodeVarint(uint64(field<<3|0))...)
	return append(dst, encodeVarint(v)...)
}

func appendProtoFloat(dst []byte, field int, v float32) []byte {
	dst = append(dst, encodeVarint(uint64(field<<3|5))...)
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], math.Float32bits(v))
	return append(dst, b[:]...)
}

func appendProtoDouble(dst []byte, field int, v float64) []byte {
	dst = append(dst, encodeVarint(uint64(field<<3|1))...)
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], math.Float64bits(v))
	return append(dst, b[:]...)
}

func buildTestTeslaMP4() []byte {
	// Build Tesla protobuf v1 payload.
	var pb []byte
	pb = appendProtoVarint(pb, 1, 1)    // version = 1
	pb = appendProtoVarint(pb, 2, 1)    // gear = D
	pb = appendProtoVarint(pb, 3, 42)   // frameSequence = 42
	pb = appendProtoFloat(pb, 4, 20.0)  // speedMps = 20 m/s (72 km/h)
	pb = appendProtoFloat(pb, 5, 35.5)  // acceleratorPedalPosition
	pb = appendProtoFloat(pb, 6, -12.5) // steeringWheelAngle
	pb = appendProtoVarint(pb, 7, 1)    // blinkerLeft = true
	pb = appendProtoVarint(pb, 9, 0)    // brakeApplied = false
	pb = appendProtoVarint(pb, 10, 2)   // autopilotState = AP
	pb = appendProtoDouble(pb, 11, 31.2304)
	pb = appendProtoDouble(pb, 12, 121.4737)
	pb = appendProtoDouble(pb, 14, 1.25)

	// Build SEI RBSP: payloadType=5, payloadSize=2+len(pb), marker 0x42 0x69, payload, trailing 0x80.
	msg := append([]byte{0x42, 0x69}, pb...)
	rbsp := []byte{5, byte(len(msg))}
	rbsp = append(rbsp, msg...)
	rbsp = append(rbsp, 0x80)

	// Escape 00 00 00/01/02/03 -> 00 00 03 xx.
	nalBody := []byte{0x06} // NAL type 6 (SEI)
	zeros := 0
	for _, b := range rbsp {
		if zeros == 2 && b <= 3 {
			nalBody = append(nalBody, 3)
			zeros = 0
		}
		nalBody = append(nalBody, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}

	// Sample 0: 4-byte length prefix + SEI NAL. Sample 1: non-SEI IDR NAL (no telemetry).
	sample0 := make([]byte, 4+len(nalBody))
	binary.BigEndian.PutUint32(sample0[0:4], uint32(len(nalBody)))
	copy(sample0[4:], nalBody)
	sample1 := []byte{0, 0, 0, 2, 0x65, 0x88}

	mdatPayload := append(append([]byte{}, sample0...), sample1...)
	mdat := makeBox("mdat", mdatPayload)
	sample0Offset := uint32(8) // immediately after mdat 8-byte header

	// Minimal avcC (lengthSizeMinusOne = 3 -> 4 bytes, 1 SPS, 1 PPS).
	avcC := makeBox("avcC", []byte{
		1, 0x4d, 0x40, 0x1f, 0xff,
		0xe1, 0x00, 0x02, 0x67, 0x4d,
		0x01, 0x00, 0x02, 0x68, 0xee,
	})
	avc1Payload := make([]byte, 78)
	binary.BigEndian.PutUint16(avc1Payload[24:26], 1280)
	binary.BigEndian.PutUint16(avc1Payload[26:28], 960)
	avc1 := makeBox("avc1", append(avc1Payload, avcC...))

	stsdBody := make([]byte, 4)
	binary.BigEndian.PutUint32(stsdBody, 1)
	stsd := makeFullBox("stsd", 0, append(stsdBody, avc1...))

	// Two samples, timescale 1000, each 100ms (0.0s..0.1s and 0.1s..0.2s).
	sttsBody := make([]byte, 12)
	binary.BigEndian.PutUint32(sttsBody[0:4], 1)
	binary.BigEndian.PutUint32(sttsBody[4:8], 2)
	binary.BigEndian.PutUint32(sttsBody[8:12], 100)
	stts := makeFullBox("stts", 0, sttsBody)

	stscBody := make([]byte, 16)
	binary.BigEndian.PutUint32(stscBody[0:4], 1)
	binary.BigEndian.PutUint32(stscBody[4:8], 1)
	binary.BigEndian.PutUint32(stscBody[8:12], 2)
	binary.BigEndian.PutUint32(stscBody[12:16], 1)
	stsc := makeFullBox("stsc", 0, stscBody)

	stszBody := make([]byte, 16)
	binary.BigEndian.PutUint32(stszBody[0:4], 0)
	binary.BigEndian.PutUint32(stszBody[4:8], 2)
	binary.BigEndian.PutUint32(stszBody[8:12], uint32(len(sample0)))
	binary.BigEndian.PutUint32(stszBody[12:16], uint32(len(sample1)))
	stsz := makeFullBox("stsz", 0, stszBody)

	stcoBody := make([]byte, 8)
	binary.BigEndian.PutUint32(stcoBody[0:4], 1)
	binary.BigEndian.PutUint32(stcoBody[4:8], sample0Offset)
	stco := makeFullBox("stco", 0, stcoBody)

	stbl := makeBox("stbl", bytes.Join([][]byte{stsd, stts, stsc, stsz, stco}, nil))
	minf := makeBox("minf", stbl)

	mdhdBody := make([]byte, 20)
	binary.BigEndian.PutUint32(mdhdBody[8:12], 1000)
	binary.BigEndian.PutUint32(mdhdBody[12:16], 200)
	mdhd := makeFullBox("mdhd", 0, mdhdBody)

	hdlrBody := make([]byte, 20)
	copy(hdlrBody[4:8], "vide")
	hdlr := makeFullBox("hdlr", 0, hdlrBody)

	mdia := makeBox("mdia", bytes.Join([][]byte{mdhd, hdlr, minf}, nil))
	trak := makeBox("trak", mdia)
	moov := makeBox("moov", trak)

	return append(mdat, moov...)
}

func TestTelemetryInspectAndReadAt(t *testing.T) {
	mp4 := buildTestTeslaMP4()
	rr := RangeReaderFromReaderAt(bytes.NewReader(mp4))

	meta, err := InspectVideo(rr, int64(len(mp4)), true)
	if err != nil {
		t.Fatalf("InspectVideo failed: %v", err)
	}
	if meta.Width != 1280 || meta.Height != 960 || meta.Codec != "avc1" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	if meta.TelemetryStatus != TelemetryAvailable || meta.Telemetry == nil {
		t.Fatalf("expected available telemetry, got status=%s err=%s", meta.TelemetryStatus, meta.TelemetryError)
	}
	if meta.Telemetry.SpeedMps != 20.0 || meta.Telemetry.Gear != 1 || !meta.Telemetry.BlinkerLeft || meta.Telemetry.AutopilotState != 2 {
		t.Fatalf("unexpected telemetry values: %+v", meta.Telemetry)
	}

	reader, err := NewTelemetryReader(rr, int64(len(mp4)))
	if err != nil {
		t.Fatalf("NewTelemetryReader failed: %v", err)
	}
	res0 := reader.ReadAt(0.05)
	if res0.Status != TelemetryAvailable || res0.Telemetry == nil || res0.Telemetry.FrameSequence != "42" {
		t.Fatalf("ReadAt(0.05) = %+v", res0)
	}
	// Sample 1 has no SEI -> should clear old data instead of falling back.
	res1 := reader.ReadAt(0.15)
	if res1.Status != TelemetryNotFound || res1.Telemetry != nil {
		t.Fatalf("ReadAt(0.15) = %+v, want not-found", res1)
	}
	// Past end -> not-found.
	resEnd := reader.ReadAt(0.25)
	if resEnd.Status != TelemetryNotFound {
		t.Fatalf("ReadAt(0.25) = %+v, want not-found", resEnd)
	}
}
