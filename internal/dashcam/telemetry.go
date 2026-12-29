package dashcam

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"sync"
)

// TelemetryStatus describes the state of Tesla SEI telemetry extraction.
type TelemetryStatus string

const (
	TelemetryAvailable   TelemetryStatus = "available"
	TelemetryNotFound    TelemetryStatus = "not-found"
	TelemetryLimited     TelemetryStatus = "limited"
	TelemetryUnsupported TelemetryStatus = "unsupported"
	TelemetryError       TelemetryStatus = "error"
)

// TeslaTelemetry holds one decoded Tesla Dashcam SEI protobuf v1 sample.
type TeslaTelemetry struct {
	SampleTimeSeconds        float64
	Version                  uint32
	FrameSequence            string
	Gear                     int32
	SpeedMps                 float32
	AcceleratorPedalPosition float32
	SteeringWheelAngle       float32
	BlinkerLeft              bool
	BlinkerRight             bool
	BrakeApplied             bool
	AutopilotState           int32
	Latitude                 float64
	Longitude                float64
	Heading                  float64
	AccelerationX            float64
	AccelerationY            float64
	AccelerationZ            float64
}

// VideoMetadata summarizes MP4 video track metadata and optional scanned telemetry.
type VideoMetadata struct {
	DurationSeconds float64
	Width           int
	Height          int
	Codec           string
	FrameRate       float64
	HasFrameRate    bool
	TotalSamples    int
	ScannedSamples  int
	TelemetryStatus TelemetryStatus
	Telemetry       *TeslaTelemetry
	TelemetryError  string
}

// TelemetryResult is returned by TelemetryReader.ReadAt.
type TelemetryResult struct {
	Status    TelemetryStatus
	Telemetry *TeslaTelemetry
	Error     string
}

// RangeReader reads exactly length bytes starting at offset.
type RangeReader func(offset int64, length int) ([]byte, error)

// RangeReaderFromReaderAt adapts any io.ReaderAt (such as *os.File or NSGo's
// Android SAF document handle) into a RangeReader.
func RangeReaderFromReaderAt(ra io.ReaderAt) RangeReader {
	return func(offset int64, length int) ([]byte, error) {
		buf := make([]byte, length)
		done := 0
		for done < length {
			n, err := ra.ReadAt(buf[done:], offset+int64(done))
			done += n
			if err != nil {
				if errors.Is(err, io.EOF) && done == length {
					break
				}
				return nil, err
			}
			if n == 0 {
				return nil, io.ErrUnexpectedEOF
			}
		}
		return buf, nil
	}
}

// RangeReaderFromReadSeeker adapts a sequential io.ReadSeeker using a mutex.
func RangeReaderFromReadSeeker(rs io.ReadSeeker) RangeReader {
	var mu sync.Mutex
	return func(offset int64, length int) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if _, err := rs.Seek(offset, io.SeekStart); err != nil {
			return nil, err
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(rs, buf); err != nil {
			return nil, err
		}
		return buf, nil
	}
}

const (
	readLimit        = 1024 * 1024
	dataLimit        = 8 * readLimit
	sampleReadWindow = 4096
	sampleReadLimit  = 128
	nalLimit         = 4096
	sampleLimit      = 120
	boxLimit         = 4096
	tableLimit       = 1_000_000
	indexLimit       = 32 * readLimit
	maxSampleAge     = 0.25
)

type errUnsupportedTelemetry struct{ msg string }

func (e errUnsupportedTelemetry) Error() string { return e.msg }

func telemetryFailure(err error) TelemetryResult {
	var unsup errUnsupportedTelemetry
	if errors.As(err, &unsup) {
		return TelemetryResult{Status: TelemetryUnsupported, Error: unsup.Error()}
	}
	return TelemetryResult{Status: TelemetryError, Error: err.Error()}
}

type mp4Box struct {
	typ   string
	start int64
	end   int64
}

type mp4Table struct {
	offset  int
	count   int
	version byte
}

type mp4Description struct {
	codec     string
	width     int
	height    int
	nalLength int
}

type sampleIndex struct {
	times      []float64
	durations  []uint32
	timescale  float64
	endSeconds float64
	sampleSize func(int) uint32
	readSample func(int) (*TeslaTelemetry, error)
}

type parseMode int

const (
	modeScan parseMode = iota
	modeDuration
	modeIndex
)

// InspectVideo parses MP4 metadata and optionally scans up to 120 samples for Tesla SEI telemetry.
func InspectVideo(read RangeReader, size int64, scanTelemetry bool) (VideoMetadata, error) {
	mode := modeDuration
	if scanTelemetry {
		mode = modeScan
	}
	meta, idx, err := parseDashcamVideo(read, size, mode)
	if err != nil {
		return meta, err
	}
	if idx == nil {
		return meta, nil
	}
	var consumed int64
	for i := range idx.times {
		length := int64(idx.sampleSize(i))
		if length > dataLimit-consumed {
			break
		}
		tel, err := idx.readSample(i)
		if err != nil {
			f := telemetryFailure(err)
			meta.TelemetryStatus = f.Status
			meta.TelemetryError = f.Error
			return meta, nil
		}
		consumed += length
		meta.ScannedSamples++
		if tel != nil {
			meta.Telemetry = tel
			meta.TelemetryStatus = TelemetryAvailable
			return meta, nil
		}
	}
	if meta.ScannedSamples < meta.TotalSamples {
		meta.TelemetryStatus = TelemetryLimited
	} else {
		meta.TelemetryStatus = TelemetryNotFound
	}
	return meta, nil
}

// TelemetryReader indexes an MP4 once and reads Tesla SEI telemetry on demand at any playback timestamp.
type TelemetryReader struct {
	Metadata    VideoMetadata
	index       *sampleIndex
	order       []int
	unavailable TelemetryResult

	mu          sync.Mutex
	cachedIndex int
	cached      *TelemetryResult
}

// NewTelemetryReader parses the MP4 index without reading media samples until ReadAt is called.
func NewTelemetryReader(read RangeReader, size int64) (*TelemetryReader, error) {
	meta, idx, err := parseDashcamVideo(read, size, modeIndex)
	if err != nil {
		return nil, err
	}
	unavail := TelemetryResult{Status: TelemetryNotFound}
	if meta.TelemetryStatus == TelemetryUnsupported {
		unavail = TelemetryResult{Status: TelemetryUnsupported, Error: meta.TelemetryError}
	}
	var order []int
	if idx != nil {
		order = make([]int, len(idx.times))
		for i := range order {
			order[i] = i
		}
		sort.Slice(order, func(a, b int) bool {
			ia, ib := order[a], order[b]
			if idx.times[ia] != idx.times[ib] {
				return idx.times[ia] < idx.times[ib]
			}
			return ia < ib
		})
	}
	return &TelemetryReader{
		Metadata:    meta,
		index:       idx,
		order:       order,
		unavailable: unavail,
		cachedIndex: -1,
	}, nil
}

func cloneResult(r TelemetryResult) TelemetryResult {
	if r.Telemetry != nil {
		cp := *r.Telemetry
		r.Telemetry = &cp
	}
	return r
}

// ReadAt returns the Tesla telemetry sample covering playback time seconds.
func (tr *TelemetryReader) ReadAt(seconds float64) TelemetryResult {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return telemetryFailure(errors.New("播放时间无效"))
	}
	if seconds < 0 || seconds >= tr.Metadata.DurationSeconds {
		return TelemetryResult{Status: TelemetryNotFound}
	}
	if tr.index == nil {
		return cloneResult(tr.unavailable)
	}
	if seconds >= tr.index.endSeconds {
		return TelemetryResult{Status: TelemetryNotFound}
	}

	idx := tr.index
	low, high := 0, len(tr.order)
	for low < high {
		mid := int(uint(low+high) >> 1)
		if idx.times[tr.order[mid]]/idx.timescale <= seconds {
			low = mid + 1
		} else {
			high = mid
		}
	}
	if low == 0 {
		return TelemetryResult{Status: TelemetryNotFound}
	}
	sample := tr.order[low-1]
	start := idx.times[sample] / idx.timescale
	end := (idx.times[sample] + float64(idx.durations[sample])) / idx.timescale
	if start < 0 || seconds >= end || seconds-start > maxSampleAge {
		return TelemetryResult{Status: TelemetryNotFound}
	}

	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.cachedIndex == sample && tr.cached != nil {
		return cloneResult(*tr.cached)
	}
	if int64(idx.sampleSize(sample)) > dataLimit {
		return telemetryFailure(errUnsupportedTelemetry{"遥测样本超过 8 MiB 限制"})
	}
	tel, err := idx.readSample(sample)
	if err != nil {
		return telemetryFailure(err)
	}
	status := TelemetryNotFound
	if tel != nil {
		status = TelemetryAvailable
	}
	res := TelemetryResult{Status: status, Telemetry: tel}
	tr.cached = &res
	tr.cachedIndex = sample
	return cloneResult(res)
}

func parseDashcamVideo(read RangeReader, size int64, mode parseMode) (VideoMetadata, *sampleIndex, error) {
	if size < 8 {
		return VideoMetadata{}, nil, errors.New("MP4 文件过短")
	}
	readBytes := func(offset int64, length int) ([]byte, error) {
		if offset < 0 || length < 0 || length > dataLimit || offset > size-int64(length) {
			return nil, errors.New("MP4 读取范围无效或超限")
		}
		if length == 0 {
			return nil, nil
		}
		out := make([]byte, length)
		for done := 0; done < length; {
			chunk := min(readLimit, length-done)
			b, err := read(offset+int64(done), chunk)
			if err != nil {
				return nil, err
			}
			if len(b) != chunk {
				return nil, errors.New("MP4 读取数据不完整")
			}
			copy(out[done:], b)
			done += chunk
		}
		return out, nil
	}

	var moov *mp4Box
	fragmented := false
	var media []mp4Box

	for offset, count := int64(0), 0; offset < size; count++ {
		if count >= boxLimit {
			return VideoMetadata{}, nil, errors.New("MP4 顶层 box 数量超限")
		}
		hdr, err := readBytes(offset, 8)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		length := int64(binary.BigEndian.Uint32(hdr[0:4]))
		hdrSize := int64(8)
		if length == 1 {
			ext, err := readBytes(offset+8, 8)
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			u := binary.BigEndian.Uint64(ext)
			if u > math.MaxInt64 {
				return VideoMetadata{}, nil, errors.New("MP4 64 位数值超出安全范围")
			}
			length = int64(u)
			hdrSize = 16
		} else if length == 0 {
			length = size - offset
		}
		if length < hdrSize || length > size-offset {
			return VideoMetadata{}, nil, errors.New("MP4 box 大小无效")
		}
		b := mp4Box{typ: string(hdr[4:8]), start: offset + hdrSize, end: offset + length}
		switch b.typ {
		case "moov":
			if moov != nil {
				return VideoMetadata{}, nil, errors.New("MP4 包含重复 moov")
			}
			if length > dataLimit {
				return VideoMetadata{}, nil, errors.New("MP4 moov 超过 8 MiB 限制")
			}
			cp := b
			moov = &cp
		case "mdat":
			media = append(media, b)
		case "moof":
			fragmented = true
		}
		offset = b.end
	}
	if moov == nil {
		return VideoMetadata{}, nil, errors.New("MP4 缺少 moov")
	}

	data, err := readBytes(moov.start, int(moov.end-moov.start))
	if err != nil {
		return VideoMetadata{}, nil, err
	}

	boxCount := 0
	children := func(start, end int) ([]mp4Box, error) {
		if start < 0 || end < start || end > len(data) {
			return nil, errors.New("MP4 数据被截断")
		}
		var out []mp4Box
		for start < end {
			boxCount++
			if boxCount > boxLimit*4 || end-start < 8 {
				return nil, errors.New("MP4 子 box 数量超限或被截断")
			}
			length := int64(binary.BigEndian.Uint32(data[start : start+4]))
			hdr := int64(8)
			if length == 1 {
				if end-start < 16 {
					return nil, errors.New("MP4 扩展 box 被截断")
				}
				u := binary.BigEndian.Uint64(data[start+8 : start+16])
				if u > math.MaxInt {
					return nil, errors.New("MP4 扩展 box 超出范围")
				}
				length = int64(u)
				hdr = 16
			} else if length == 0 {
				length = int64(end - start)
			}
			if length < hdr || length > int64(end-start) {
				return nil, errors.New("MP4 子 box 大小无效")
			}
			out = append(out, mp4Box{
				typ:   string(data[start+4 : start+8]),
				start: int64(start) + hdr,
				end:   int64(start) + length,
			})
			start += int(length)
		}
		return out, nil
	}

	unique := func(boxes []mp4Box, typ string, required bool) (*mp4Box, error) {
		var found *mp4Box
		for i := range boxes {
			if boxes[i].typ == typ {
				if found != nil {
					return nil, fmt.Errorf("MP4 %s 重复", typ)
				}
				found = &boxes[i]
			}
		}
		if required && found == nil {
			return nil, fmt.Errorf("MP4 %s 缺失", typ)
		}
		return found, nil
	}

	fullBox := func(b mp4Box, minimum int, versions ...byte) (byte, error) {
		if int(b.end-b.start) < minimum {
			return 0, fmt.Errorf("MP4 %s 被截断", b.typ)
		}
		ver := data[b.start]
		ok := false
		for _, v := range versions {
			if ver == v {
				ok = true
				break
			}
		}
		if !ok {
			return 0, fmt.Errorf("MP4 %s 版本不支持", b.typ)
		}
		if binary.BigEndian.Uint32(data[b.start:b.start+4])&0xffffff != 0 {
			return 0, fmt.Errorf("MP4 %s 标志无效", b.typ)
		}
		return ver, nil
	}

	parseTable := func(b mp4Box, stride int, versions ...byte) (mp4Table, error) {
		ver, err := fullBox(b, 8, versions...)
		if err != nil {
			return mp4Table{}, err
		}
		cnt := int(binary.BigEndian.Uint32(data[b.start+4 : b.start+8]))
		if cnt > tableLimit || int(b.end-b.start) != 8+stride*cnt {
			return mp4Table{}, fmt.Errorf("MP4 %s 表大小无效或超限", b.typ)
		}
		return mp4Table{offset: int(b.start) + 8, count: cnt, version: ver}, nil
	}

	root, err := children(0, len(data))
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if mvex, err := unique(root, "mvex", false); err != nil {
		return VideoMetadata{}, nil, err
	} else if mvex != nil {
		fragmented = true
	}

	var track []mp4Box
	var selectedTrack []mp4Box
	for _, trak := range root {
		if trak.typ != "trak" {
			continue
		}
		tb, err := children(int(trak.start), int(trak.end))
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		mdia, err := unique(tb, "mdia", true)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		mb, err := children(int(mdia.start), int(mdia.end))
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		hdlr, err := unique(mb, "hdlr", true)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		if _, err := fullBox(*hdlr, 24, 0); err != nil {
			return VideoMetadata{}, nil, err
		}
		if string(data[hdlr.start+8:hdlr.start+12]) == "vide" && track == nil {
			track = mb
			selectedTrack = tb
		}
	}
	if track == nil {
		return VideoMetadata{}, nil, errors.New("MP4 缺少视频轨道")
	}

	mdhd, err := unique(track, "mdhd", true)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	mdhdVer, err := fullBox(*mdhd, 24, 0, 1)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	minLen := 24
	tsOff := 12
	durOff := 16
	if mdhdVer == 1 {
		minLen = 36
		tsOff = 20
		durOff = 24
	}
	if int(mdhd.end-mdhd.start) < minLen {
		return VideoMetadata{}, nil, errors.New("MP4 mdhd 被截断")
	}
	timescale := binary.BigEndian.Uint32(data[int(mdhd.start)+tsOff : int(mdhd.start)+tsOff+4])
	if timescale == 0 {
		return VideoMetadata{}, nil, errors.New("MP4 视频时间基无效")
	}
	var mediaDuration uint64
	if mdhdVer == 1 {
		raw := binary.BigEndian.Uint64(data[int(mdhd.start)+durOff : int(mdhd.start)+durOff+8])
		if raw != math.MaxUint64 {
			mediaDuration = raw
		}
	} else {
		raw := binary.BigEndian.Uint32(data[int(mdhd.start)+durOff : int(mdhd.start)+durOff+4])
		if raw != math.MaxUint32 {
			mediaDuration = uint64(raw)
		}
	}

	minf, err := unique(track, "minf", true)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	minfChildren, err := children(int(minf.start), int(minf.end))
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	stbl, err := unique(minfChildren, "stbl", true)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	boxes, err := children(int(stbl.start), int(stbl.end))
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	stsd, err := unique(boxes, "stsd", true)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if _, err := fullBox(*stsd, 8, 0); err != nil {
		return VideoMetadata{}, nil, err
	}
	entries, err := children(int(stsd.start)+8, int(stsd.end))
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	stsdCount := int(binary.BigEndian.Uint32(data[stsd.start+4 : stsd.start+8]))
	if len(entries) == 0 || len(entries) != stsdCount {
		return VideoMetadata{}, nil, errors.New("MP4 stsd 条目数无效")
	}

	descriptions := make([]mp4Description, len(entries))
	for i, entry := range entries {
		if int(entry.end-entry.start) < 78 {
			return VideoMetadata{}, nil, errors.New("MP4 视频描述被截断")
		}
		desc := mp4Description{
			codec:  entry.typ,
			width:  int(binary.BigEndian.Uint16(data[entry.start+24 : entry.start+26])),
			height: int(binary.BigEndian.Uint16(data[entry.start+26 : entry.start+28])),
		}
		if desc.width <= 0 || desc.height <= 0 {
			return VideoMetadata{}, nil, errors.New("MP4 视频尺寸无效")
		}
		if entry.typ == "avc1" || entry.typ == "avc3" {
			sub, err := children(int(entry.start)+78, int(entry.end))
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			avcC, err := unique(sub, "avcC", true)
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			if int(avcC.end-avcC.start) < 7 || data[avcC.start] != 1 {
				return VideoMetadata{}, nil, errors.New("MP4 avcC 无效")
			}
			desc.nalLength = int(data[avcC.start+4]&3) + 1
			if desc.nalLength == 3 {
				return VideoMetadata{}, nil, errors.New("MP4 AVC NAL 长度格式无效")
			}
			pos := int(avcC.start) + 6
			avcEnd := int(avcC.end)
			skipParamSets := func(n int) error {
				for k := 0; k < n; k++ {
					if pos+2 > avcEnd {
						return errors.New("MP4 avcC 参数集被截断")
					}
					l := int(binary.BigEndian.Uint16(data[pos : pos+2]))
					pos += 2
					if l <= 0 || l > avcEnd-pos {
						return errors.New("MP4 avcC 参数集大小无效")
					}
					pos += l
				}
				return nil
			}
			if err := skipParamSets(int(data[avcC.start+5] & 31)); err != nil {
				return VideoMetadata{}, nil, err
			}
			if pos >= avcEnd {
				return VideoMetadata{}, nil, errors.New("MP4 avcC 缺少 PPS 数量")
			}
			ppsCount := int(data[pos])
			pos++
			if err := skipParamSets(ppsCount); err != nil {
				return VideoMetadata{}, nil, err
			}
			if pos < avcEnd {
				if avcEnd-pos < 4 {
					return VideoMetadata{}, nil, errors.New("MP4 avcC 扩展被截断")
				}
				pos += 3
				extCount := int(data[pos])
				pos++
				if err := skipParamSets(extCount); err != nil {
					return VideoMetadata{}, nil, err
				}
			}
			if pos != avcEnd {
				return VideoMetadata{}, nil, errors.New("MP4 avcC 包含无效尾部")
			}
		}
		descriptions[i] = desc
	}

	stsz, err := unique(boxes, "stsz", !fragmented)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	totalSamples := 0
	var fixedSize uint32
	sizesOffset := 0
	if stsz != nil {
		if _, err := fullBox(*stsz, 12, 0); err != nil {
			return VideoMetadata{}, nil, err
		}
		fixedSize = binary.BigEndian.Uint32(data[stsz.start+4 : stsz.start+8])
		totalSamples = int(binary.BigEndian.Uint32(data[stsz.start+8 : stsz.start+12]))
		sizesOffset = int(stsz.start) + 12
		expectedBytes := totalSamples * 4
		if fixedSize != 0 {
			expectedBytes = 0
		}
		if (fixedSize == 0 && totalSamples > tableLimit) || int(stsz.end)-sizesOffset != expectedBytes {
			return VideoMetadata{}, nil, errors.New("MP4 stsz 表大小无效或超限")
		}
	}
	sampleSize := func(i int) uint32 {
		if fixedSize != 0 {
			return fixedSize
		}
		off := sizesOffset + i*4
		return binary.BigEndian.Uint32(data[off : off+4])
	}

	canIndex := totalSamples <= tableLimit && totalSamples*28 <= indexLimit
	indexedSamples := 0
	switch mode {
	case modeDuration:
		indexedSamples = 0
	case modeIndex:
		if canIndex {
			indexedSamples = totalSamples
		} else {
			indexedSamples = min(totalSamples, sampleLimit)
		}
	default:
		indexedSamples = min(totalSamples, sampleLimit)
	}

	times := make([]float64, indexedSamples)
	durations := make([]uint32, indexedSamples)
	var ticks uint64
	timingSamples := 0
	sttsBox, err := unique(boxes, "stts", !fragmented)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if sttsBox != nil {
		stts, err := parseTable(*sttsBox, 8, 0)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		for i := 0; i < stts.count; i++ {
			cnt := int(binary.BigEndian.Uint32(data[stts.offset+i*8 : stts.offset+i*8+4]))
			delta := binary.BigEndian.Uint32(data[stts.offset+i*8+4 : stts.offset+i*8+8])
			if cnt <= 0 {
				return VideoMetadata{}, nil, errors.New("MP4 stts 包含空条目")
			}
			limit := min(cnt, max(0, indexedSamples-timingSamples))
			for j := 0; j < limit; j++ {
				times[timingSamples+j] = float64(ticks) + float64(j)*float64(delta)
				durations[timingSamples+j] = delta
			}
			ticks += uint64(cnt) * uint64(delta)
			timingSamples += cnt
		}
		if timingSamples != totalSamples {
			return VideoMetadata{}, nil, errors.New("MP4 stts 与 stsz 样本数不一致")
		}
	}

	cttsBox, err := unique(boxes, "ctts", false)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if cttsBox != nil {
		ctts, err := parseTable(*cttsBox, 8, 0, 1)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		idx := 0
		for i := 0; i < ctts.count; i++ {
			cnt := int(binary.BigEndian.Uint32(data[ctts.offset+i*8 : ctts.offset+i*8+4]))
			if cnt <= 0 {
				return VideoMetadata{}, nil, errors.New("MP4 ctts 包含空条目")
			}
			raw := binary.BigEndian.Uint32(data[ctts.offset+i*8+4 : ctts.offset+i*8+8])
			var off float64
			if ctts.version == 1 {
				off = float64(int32(raw))
			} else {
				off = float64(raw)
			}
			end := min(idx+cnt, len(times))
			for j := idx; j < end; j++ {
				times[j] += off
			}
			idx += cnt
		}
		if idx != totalSamples {
			return VideoMetadata{}, nil, errors.New("MP4 ctts 样本数不一致")
		}
	}

	stscBox, err := unique(boxes, "stsc", !fragmented)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	var stsc *mp4Table
	if stscBox != nil {
		t, err := parseTable(*stscBox, 12, 0)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		stsc = &t
	}

	usedDesc := make(map[int]struct{})
	if stsc != nil {
		for i := 0; i < stsc.count; i++ {
			di := int(binary.BigEndian.Uint32(data[stsc.offset+i*12+8:stsc.offset+i*12+12])) - 1
			if di < 0 || di >= len(descriptions) {
				return VideoMetadata{}, nil, errors.New("MP4 stsc 视频描述索引无效")
			}
			usedDesc[di] = struct{}{}
		}
	}
	firstIdx := 0
	if stsc != nil && stsc.count > 0 {
		firstIdx = int(binary.BigEndian.Uint32(data[stsc.offset+8:stsc.offset+12])) - 1
	}
	first := descriptions[firstIdx]

	durTicks := ticks
	if durTicks == 0 {
		durTicks = mediaDuration
	}
	res := VideoMetadata{
		DurationSeconds: float64(durTicks) / float64(timescale),
		Width:           first.width,
		Height:          first.height,
		Codec:           first.codec,
		TotalSamples:    totalSamples,
		TelemetryStatus: TelemetryNotFound,
	}
	if ticks > 0 {
		res.FrameRate = float64(totalSamples) * float64(timescale) / float64(ticks)
		res.HasFrameRate = true
	}
	if mode == modeDuration {
		if totalSamples > 0 {
			res.TelemetryStatus = TelemetryLimited
		}
		return res, nil, nil
	}

	var unsupportedCodecs []string
	if len(usedDesc) == 0 {
		if first.nalLength == 0 {
			unsupportedCodecs = append(unsupportedCodecs, first.codec)
		}
	} else {
		for di := range usedDesc {
			if descriptions[di].nalLength == 0 {
				unsupportedCodecs = append(unsupportedCodecs, descriptions[di].codec)
			}
		}
	}
	if fragmented || len(unsupportedCodecs) > 0 {
		res.TelemetryStatus = TelemetryUnsupported
		if fragmented {
			res.TelemetryError = "暂不支持分片 MP4 的遥测解析"
		} else {
			res.TelemetryError = fmt.Sprintf("暂不支持视频编码：%v", unsupportedCodecs)
		}
		return res, nil, nil
	}

	endSeconds := res.DurationSeconds
	if mode == modeIndex {
		if totalSamples > 0 {
			res.TelemetryStatus = TelemetryLimited
		}
		if !canIndex {
			res.TelemetryStatus = TelemetryUnsupported
			res.TelemetryError = "MP4 播放时间索引超过样本数或内存限制"
			return res, nil, nil
		}
		var presEnd float64
		for i := range times {
			if e := times[i] + float64(durations[i]); e > presEnd {
				presEnd = e
			}
		}
		if sec := presEnd / float64(timescale); sec > res.DurationSeconds {
			res.DurationSeconds = sec
		}

		mvhd, err := unique(root, "mvhd", false)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		var movieScale uint32
		if mvhd != nil {
			ver, err := fullBox(*mvhd, 100, 0, 1)
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			minMvhd, mTsOff, mDurOff := 100, 12, 16
			if ver == 1 {
				minMvhd, mTsOff, mDurOff = 112, 20, 24
			}
			if int(mvhd.end-mvhd.start) < minMvhd {
				return VideoMetadata{}, nil, errors.New("MP4 mvhd 被截断")
			}
			movieScale = binary.BigEndian.Uint32(data[int(mvhd.start)+mTsOff : int(mvhd.start)+mTsOff+4])
			if movieScale == 0 {
				return VideoMetadata{}, nil, errors.New("MP4 影片时间基无效")
			}
			if ver == 1 {
				d := binary.BigEndian.Uint64(data[int(mvhd.start)+mDurOff : int(mvhd.start)+mDurOff+8])
				if d != math.MaxUint64 {
					res.DurationSeconds = float64(d) / float64(movieScale)
				}
			} else {
				d := binary.BigEndian.Uint32(data[int(mvhd.start)+mDurOff : int(mvhd.start)+mDurOff+4])
				if d != math.MaxUint32 {
					res.DurationSeconds = float64(d) / float64(movieScale)
				}
			}
		}
		endSeconds = res.DurationSeconds

		edts, err := unique(selectedTrack, "edts", false)
		if err != nil {
			return VideoMetadata{}, nil, err
		}
		if edts != nil {
			ec, err := children(int(edts.start), int(edts.end))
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			elst, err := unique(ec, "elst", true)
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			if int(elst.end-elst.start) < 4 {
				return VideoMetadata{}, nil, errors.New("MP4 elst 被截断")
			}
			ver := data[elst.start]
			if ver > 1 {
				res.TelemetryStatus = TelemetryUnsupported
				res.TelemetryError = "暂不支持此 MP4 elst 编辑列表版本"
				return res, nil, nil
			}
			stride := 12
			if ver == 1 {
				stride = 20
			}
			edits, err := parseTable(*elst, stride, 0, 1)
			if err != nil {
				return VideoMetadata{}, nil, err
			}
			at := edits.offset
			identity := false
			var editDur uint64
			if edits.count == 1 && movieScale > 0 {
				if ver == 1 {
					editDur = binary.BigEndian.Uint64(data[at : at+8])
					mediaTime := int64(binary.BigEndian.Uint64(data[at+8 : at+16]))
					rateInt := int16(binary.BigEndian.Uint16(data[at+16 : at+18]))
					rateFrac := int16(binary.BigEndian.Uint16(data[at+18 : at+20]))
					identity = mediaTime == 0 && rateInt == 1 && rateFrac == 0
				} else {
					editDur = uint64(binary.BigEndian.Uint32(data[at : at+4]))
					mediaTime := int32(binary.BigEndian.Uint32(data[at+4 : at+8]))
					rateInt := int16(binary.BigEndian.Uint16(data[at+8 : at+10]))
					rateFrac := int16(binary.BigEndian.Uint16(data[at+10 : at+12]))
					identity = mediaTime == 0 && rateInt == 1 && rateFrac == 0
				}
			}
			if !identity {
				res.TelemetryStatus = TelemetryUnsupported
				res.TelemetryError = "暂不支持此 MP4 elst 编辑列表的播放时间映射"
				return res, nil, nil
			}
			if e := float64(editDur) / float64(movieScale); e < endSeconds {
				endSeconds = e
			}
		}
	}

	if stsc == nil {
		return VideoMetadata{}, nil, errors.New("MP4 缺少 stsc")
	}
	stco, err := unique(boxes, "stco", false)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	co64, err := unique(boxes, "co64", false)
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if (stco == nil) == (co64 == nil) {
		return VideoMetadata{}, nil, errors.New("MP4 必须包含一个 stco 或 co64")
	}
	var chunkTable mp4Table
	is64 := co64 != nil
	if is64 {
		chunkTable, err = parseTable(*co64, 8, 0)
	} else {
		chunkTable, err = parseTable(*stco, 4, 0)
	}
	if err != nil {
		return VideoMetadata{}, nil, err
	}
	if !((totalSamples == 0 && stsc.count == 0 && chunkTable.count == 0) ||
		(totalSamples > 0 && stsc.count > 0 && chunkTable.count > 0)) {
		return VideoMetadata{}, nil, errors.New("MP4 样本与分块表不一致")
	}

	offsets := make([]int64, indexedSamples)
	descIndices := make([]int, indexedSamples)
	sampleIdx := 0
	for run := 0; run < stsc.count; run++ {
		at := stsc.offset + run*12
		firstChunk := int(binary.BigEndian.Uint32(data[at : at+4]))
		perChunk := int(binary.BigEndian.Uint32(data[at+4 : at+8]))
		descNum := int(binary.BigEndian.Uint32(data[at+8 : at+12]))
		nextChunk := chunkTable.count + 1
		if run+1 < stsc.count {
			nextChunk = int(binary.BigEndian.Uint32(data[at+12 : at+16]))
		}
		if (run == 0 && firstChunk != 1) || firstChunk <= 0 || nextChunk <= firstChunk ||
			nextChunk > chunkTable.count+1 || perChunk <= 0 || descNum <= 0 || descNum > len(descriptions) {
			return VideoMetadata{}, nil, errors.New("MP4 stsc 映射无效")
		}
		if sampleIdx+(nextChunk-firstChunk)*perChunk > totalSamples {
			return VideoMetadata{}, nil, errors.New("MP4 分块样本数超出 stsz")
		}
		for chunk := firstChunk; chunk < nextChunk; chunk++ {
			var chunkOff int64
			if is64 {
				e := chunkTable.offset + (chunk-1)*8
				u := binary.BigEndian.Uint64(data[e : e+8])
				if u > math.MaxInt64 {
					return VideoMetadata{}, nil, errors.New("MP4 偏移超出安全范围")
				}
				chunkOff = int64(u)
			} else {
				e := chunkTable.offset + (chunk-1)*4
				chunkOff = int64(binary.BigEndian.Uint32(data[e : e+4]))
			}
			var chunkLen int64
			if fixedSize != 0 {
				chunkLen = int64(fixedSize) * int64(perChunk)
			} else {
				for i := 0; i < perChunk; i++ {
					chunkLen += int64(sampleSize(sampleIdx + i))
				}
			}
			chunkEnd := chunkOff + chunkLen
			lo, hi := 0, len(media)
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if media[mid].start <= chunkOff {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			if lo == 0 || chunkEnd > media[lo-1].end {
				return VideoMetadata{}, nil, errors.New("MP4 样本超出 mdat 范围")
			}
			pos := chunkOff
			limit := min(perChunk, max(0, indexedSamples-sampleIdx))
			for i := 0; i < limit; i++ {
				offsets[sampleIdx+i] = pos
				descIndices[sampleIdx+i] = descNum - 1
				pos += int64(sampleSize(sampleIdx + i))
			}
			sampleIdx += perChunk
		}
	}
	if sampleIdx != totalSamples {
		return VideoMetadata{}, nil, errors.New("MP4 分块表未覆盖全部样本")
	}

	idx := &sampleIndex{
		times:      times,
		durations:  durations,
		timescale:  float64(timescale),
		endSeconds: endSeconds,
		sampleSize: sampleSize,
		readSample: func(i int) (*TeslaTelemetry, error) {
			return inspectAvcSample(
				func(off int64, l int) ([]byte, error) { return readBytes(offsets[i]+off, l) },
				int(sampleSize(i)),
				descriptions[descIndices[i]].nalLength,
				times[i]/float64(timescale),
			)
		},
	}
	return res, idx, nil
}

func inspectAvcSample(read RangeReader, size, lengthSize int, sampleTime float64) (*TeslaTelemetry, error) {
	var buf []byte
	bufStart := 0
	ranges := 0

	bytesAt := func(offset, length int) ([]byte, error) {
		bufEnd := bufStart + len(buf)
		if offset >= bufStart && offset+length <= bufEnd {
			return buf[offset-bufStart : offset-bufStart+length], nil
		}
		var retained []byte
		if offset >= bufStart && offset < bufEnd {
			retained = buf[offset-bufStart:]
		}
		count := min(size-offset, max(sampleReadWindow, length))
		need := count - len(retained)
		ranges += (need + readLimit - 1) / readLimit
		if ranges > sampleReadLimit {
			return nil, errUnsupportedTelemetry{"遥测样本读取次数超限"}
		}
		next := make([]byte, count)
		copy(next, retained)
		more, err := read(int64(offset+len(retained)), need)
		if err != nil {
			return nil, err
		}
		copy(next[len(retained):], more)
		buf = next
		bufStart = offset
		return buf[:length], nil
	}

	var found *TeslaTelemetry
	nals := 0
	for pos := 0; pos < size; {
		nals++
		if nals > nalLimit {
			return nil, errUnsupportedTelemetry{"遥测样本 NAL 数量超限"}
		}
		if size-pos < lengthSize {
			return nil, errors.New("AVC NAL 长度被截断")
		}
		hdrLen := min(lengthSize+1, size-pos)
		hdr, err := bytesAt(pos, hdrLen)
		if err != nil {
			return nil, err
		}
		nalLen := 0
		for i := 0; i < lengthSize; i++ {
			nalLen = nalLen*256 + int(hdr[i])
		}
		pos += lengthSize
		if nalLen <= 0 || nalLen > size-pos {
			return nil, errors.New("AVC NAL 边界无效")
		}
		end := pos + nalLen
		if hdr[lengthSize]&0x80 != 0 {
			return nil, errors.New("AVC NAL 头无效")
		}
		if hdr[lengthSize]&31 == 6 {
			nalData, err := bytesAt(pos, nalLen)
			if err != nil {
				return nil, err
			}
			rbsp := make([]byte, 0, nalLen-1)
			zeros := 0
			for i := 1; i < len(nalData); i++ {
				b := nalData[i]
				if zeros == 2 && b == 3 {
					if i+1 >= len(nalData) || nalData[i+1] > 3 {
						return nil, errors.New("SEI 防竞争字节无效")
					}
					zeros = 0
					continue
				}
				if zeros >= 2 && b <= 2 {
					return nil, errors.New("SEI 缺少防竞争字节")
				}
				rbsp = append(rbsp, b)
				if b == 0 {
					zeros++
				} else {
					zeros = 0
				}
			}
			cursor := 0
			count := len(rbsp)
			readExt := func() (int, error) {
				v := 0
				for {
					if cursor >= count {
						return 0, errors.New("SEI 消息头被截断")
					}
					b := rbsp[cursor]
					cursor++
					v += int(b)
					if b != 255 {
						return v, nil
					}
				}
			}
			for cursor < count && !(cursor == count-1 && rbsp[cursor] == 0x80) {
				msgType, err := readExt()
				if err != nil {
					return nil, err
				}
				msgSize, err := readExt()
				if err != nil {
					return nil, err
				}
				if msgSize > count-cursor-1 {
					return nil, errors.New("SEI 声明的消息边界无效")
				}
				msgEnd := cursor + msgSize
				if msgType == 5 && found == nil {
					at := cursor
					for at < msgEnd && rbsp[at] == 0x42 {
						at++
					}
					if at > cursor && at < msgEnd && rbsp[at] == 0x69 {
						if at-cursor > 256 {
							return nil, errors.New("Tesla SEI 标记长度超限")
						}
						tel, err := decodeTelemetry(rbsp[at+1:msgEnd], sampleTime)
						if err != nil {
							return nil, err
						}
						found = tel
					}
				}
				cursor = msgEnd
			}
			if cursor != count-1 || rbsp[cursor] != 0x80 {
				return nil, errors.New("SEI 缺少有效 RBSP 结束标记")
			}
		}
		pos = end
	}
	return found, nil
}

func decodeTelemetry(data []byte, sampleTime float64) (*TeslaTelemetry, error) {
	pos := 0
	fields := 0

	readVarint := func() (uint64, error) {
		var val uint64
		for i := 0; i < 10; i++ {
			if pos >= len(data) {
				return 0, errors.New("Tesla protobuf varint 被截断")
			}
			b := data[pos]
			pos++
			if i == 9 && b > 1 {
				return 0, errors.New("Tesla protobuf varint 溢出")
			}
			val |= uint64(b&0x7f) << (i * 7)
			if b&0x80 == 0 {
				if i > 0 && b == 0 {
					return 0, errors.New("Tesla protobuf varint 编码过长")
				}
				return val, nil
			}
		}
		return 0, errors.New("Tesla protobuf varint 编码过长")
	}

	readUint32 := func() (uint32, error) {
		v, err := readVarint()
		if err != nil {
			return 0, err
		}
		if v > math.MaxUint32 {
			return 0, errors.New("Tesla protobuf uint32 溢出")
		}
		return uint32(v), nil
	}

	readTag := func() (int, int, error) {
		fields++
		if fields > 65536 {
			return 0, 0, errors.New("Tesla protobuf 字段数量超限")
		}
		key, err := readUint32()
		if err != nil {
			return 0, 0, err
		}
		if key < 8 {
			return 0, 0, errors.New("Tesla protobuf 字段编号无效")
		}
		return int(key >> 3), int(key & 7), nil
	}

	advance := func(n int) error {
		if n < 0 || pos > len(data)-n {
			return errors.New("Tesla protobuf 数据被截断")
		}
		pos += n
		return nil
	}

	var skip func(field, wire, depth int) error
	skip = func(field, wire, depth int) error {
		switch wire {
		case 0:
			_, err := readVarint()
			return err
		case 1:
			return advance(8)
		case 2:
			l, err := readUint32()
			if err != nil {
				return err
			}
			return advance(int(l))
		case 5:
			return advance(4)
		case 3:
			if depth >= 16 {
				return errors.New("Tesla protobuf 分组嵌套超限")
			}
			for pos < len(data) {
				nf, nw, err := readTag()
				if err != nil {
					return err
				}
				if nw == 4 {
					if nf != field {
						return errors.New("Tesla protobuf 分组边界无效")
					}
					return nil
				}
				if err := skip(nf, nw, depth+1); err != nil {
					return err
				}
			}
			return errors.New("Tesla protobuf 分组被截断")
		default:
			return errors.New("Tesla protobuf wire type 无效")
		}
	}

	hasVersion := false
	var version uint32
	for pos < len(data) {
		f, w, err := readTag()
		if err != nil {
			return nil, err
		}
		if f == 1 {
			if w != 0 {
				return nil, errors.New("Tesla protobuf 版本字段类型无效")
			}
			version, err = readUint32()
			if err != nil {
				return nil, err
			}
			hasVersion = true
		} else if err := skip(f, w, 0); err != nil {
			return nil, err
		}
	}
	if !hasVersion {
		return nil, errors.New("Tesla 遥测缺少版本字段")
	}
	if version != 1 {
		return nil, errUnsupportedTelemetry{fmt.Sprintf("不支持 Tesla 遥测版本 %d（仅支持版本 1）", version)}
	}

	res := &TeslaTelemetry{
		SampleTimeSeconds: sampleTime,
		Version:           version,
		FrameSequence:     "0",
	}
	pos = 0
	fields = 0
	for pos < len(data) {
		f, w, err := readTag()
		if err != nil {
			return nil, err
		}
		if f > 16 {
			if err := skip(f, w, 0); err != nil {
				return nil, err
			}
			continue
		}
		expectedWire := 0
		if f >= 11 {
			expectedWire = 1
		} else if f >= 4 && f <= 6 {
			expectedWire = 5
		}
		if w != expectedWire {
			return nil, fmt.Errorf("Tesla protobuf 字段 %d 类型无效", f)
		}
		switch w {
		case 1:
			if pos > len(data)-8 {
				return nil, errors.New("Tesla protobuf double 被截断")
			}
			val := math.Float64frombits(binary.LittleEndian.Uint64(data[pos : pos+8]))
			if math.IsNaN(val) || math.IsInf(val, 0) {
				return nil, errors.New("Tesla 遥测包含非有限浮点数")
			}
			pos += 8
			switch f {
			case 11:
				res.Latitude = val
			case 12:
				res.Longitude = val
			case 13:
				res.Heading = val
			case 14:
				res.AccelerationX = val
			case 15:
				res.AccelerationY = val
			case 16:
				res.AccelerationZ = val
			}
		case 5:
			if pos > len(data)-4 {
				return nil, errors.New("Tesla protobuf float 被截断")
			}
			val := math.Float32frombits(binary.LittleEndian.Uint32(data[pos : pos+4]))
			if math.IsNaN(float64(val)) || math.IsInf(float64(val), 0) {
				return nil, errors.New("Tesla 遥测包含非有限浮点数")
			}
			pos += 4
			switch f {
			case 4:
				res.SpeedMps = val
			case 5:
				res.AcceleratorPedalPosition = val
			case 6:
				res.SteeringWheelAngle = val
			}
		default:
			switch f {
			case 1:
				if _, err := readUint32(); err != nil {
					return nil, err
				}
			case 3:
				v, err := readVarint()
				if err != nil {
					return nil, err
				}
				res.FrameSequence = strconv.FormatUint(v, 10)
			case 7, 8, 9:
				v, err := readVarint()
				if err != nil {
					return nil, err
				}
				b := v != 0
				switch f {
				case 7:
					res.BlinkerLeft = b
				case 8:
					res.BlinkerRight = b
				case 9:
					res.BrakeApplied = b
				}
			case 2, 10:
				v, err := readVarint()
				if err != nil {
					return nil, err
				}
				if v > math.MaxUint32 && v < 0xffffffff80000000 {
					return nil, errors.New("Tesla protobuf 枚举溢出")
				}
				num := int32(v)
				if f == 2 {
					res.Gear = num
				} else {
					res.AutopilotState = num
				}
			}
		}
	}
	return res, nil
}
