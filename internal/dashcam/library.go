package dashcam

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Category defines the top-level TeslaCam clip directories.
type Category struct {
	Name      string
	Directory string
}

var Categories = []Category{
	{Name: "最近", Directory: "RecentClips"},
	{Name: "保存", Directory: "SavedClips"},
	{Name: "哨兵", Directory: "SentryClips"},
}

var CameraNames = map[string]string{
	"front":          "前方",
	"back":           "后方",
	"left_repeater":  "左侧",
	"right_repeater": "右侧",
	"left":           "左侧",
	"right":          "右侧",
	"left_pillar":    "左柱",
	"right_pillar":   "右柱",
}

// Entry represents a file inside a picked directory (slash-separated relative path).
type Entry struct {
	Name       string
	Path       string
	IsDir      bool
	Size       int64 // -1 when unknown
	ModifiedAt time.Time
}

// Video is one camera angle belonging to a clip.
type Video struct {
	Camera string
	Entry  Entry
}

// Clip groups synchronized camera recordings captured at the same timestamp.
type Clip struct {
	ID     string
	Date   string
	Time   string
	Folder string
	Videos []Video
	Files  []Entry
}

// CameraSlot describes one tile in the 2x2 dashcam viewer.
type CameraSlot struct {
	Name   string
	Camera string
	Video  *Video
}

// ScanProgress reports incremental scan progress.
type ScanProgress func(directories, clips int)

var clipPattern = regexp.MustCompile(`(?i)^(\d{4}-\d{2}-\d{2})_(\d{2}-\d{2}-\d{2})-(.+)\.mp4$`)

const (
	maxScanDepth = 32
	maxScanDirs  = 10000
)

// FindCategoryDir finds a matching top-level subdirectory (case-insensitive) inside rootDir.
func FindCategoryDir(fsys fs.FS, rootDir, targetName string) (string, bool, error) {
	if rootDir == "" {
		rootDir = "."
	}
	entries, err := fs.ReadDir(fsys, rootDir)
	if err != nil {
		return "", false, err
	}
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), targetName) {
			if rootDir == "." {
				return e.Name(), true, nil
			}
			return path.Join(rootDir, e.Name()), true, nil
		}
	}
	return "", false, nil
}

// ScanClips traverses fsys starting from startDir (e.g. "." or "RecentClips")
// and groups TeslaCam MP4 recordings into Clip values sorted newest-first.
func ScanClips(ctx context.Context, fsys fs.FS, startDir, rootLabel string, onProgress ScanProgress) ([]Clip, error) {
	if startDir == "" {
		startDir = "."
	}
	type item struct {
		dir    string
		folder string
		depth  int
	}
	queue := []item{{dir: startDir, folder: rootLabel, depth: 0}}
	visited := make(map[string]struct{}, 32)
	var clips []Clip

	for idx := 0; idx < len(queue); idx++ {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		cur := queue[idx]
		if _, seen := visited[cur.dir]; seen {
			continue
		}
		if cur.depth > maxScanDepth || len(visited) >= maxScanDirs {
			return nil, errors.New("录像目录层级或数量过多，请选择更具体的 TeslaCam 文件夹")
		}
		visited[cur.dir] = struct{}{}

		dirEntries, err := fs.ReadDir(fsys, cur.dir)
		if err != nil {
			return nil, fmt.Errorf("读取目录 %s 失败: %w", cur.dir, err)
		}
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}

		folder := cur.folder
		if folder == "" {
			if cur.dir == "." {
				folder = "TeslaCam"
			} else {
				folder = path.Base(cur.dir)
			}
		}

		var files []Entry
		var entries []Entry
		for _, de := range dirEntries {
			name := de.Name()
			rel := name
			if cur.dir != "." {
				rel = path.Join(cur.dir, name)
			}
			entry := Entry{
				Name:  name,
				Path:  rel,
				IsDir: de.IsDir(),
				Size:  -1,
			}
			if info, infoErr := de.Info(); infoErr == nil {
				entry.Size = info.Size()
				entry.ModifiedAt = info.ModTime()
			}
			entries = append(entries, entry)
			if !entry.IsDir && !strings.HasPrefix(name, "._") {
				files = append(files, entry)
			}
		}

		groupOrder := make([]string, 0, 8)
		groups := make(map[string]*Clip)
		for _, entry := range entries {
			if entry.IsDir {
				queue = append(queue, item{
					dir:    entry.Path,
					folder: folder + "/" + entry.Name,
					depth:  cur.depth + 1,
				})
				continue
			}
			if strings.HasPrefix(entry.Name, "._") || !strings.HasSuffix(strings.ToLower(entry.Name), ".mp4") {
				continue
			}
			match := clipPattern.FindStringSubmatch(entry.Name)
			key := entry.Path
			dateStr := ""
			timeStr := entry.Name
			camera := "unknown"
			if match != nil {
				key = match[1] + "_" + match[2]
				dateStr = match[1]
				timeStr = strings.ReplaceAll(match[2], "-", ":")
				camera = strings.ToLower(match[3])
			}
			clip, ok := groups[key]
			if !ok {
				clip = &Clip{
					ID:     cur.dir + "::" + key,
					Date:   dateStr,
					Time:   timeStr,
					Folder: folder,
					Files:  files,
				}
				groups[key] = clip
				groupOrder = append(groupOrder, key)
			}
			clip.Videos = append(clip.Videos, Video{
				Camera: camera,
				Entry:  entry,
			})
		}
		for _, key := range groupOrder {
			clips = append(clips, *groups[key])
		}
		if onProgress != nil {
			onProgress(len(visited), len(clips))
		}
	}

	sort.Slice(clips, func(i, j int) bool {
		if clips[i].Date != clips[j].Date {
			return clips[i].Date > clips[j].Date
		}
		if clips[i].Time != clips[j].Time {
			return clips[i].Time > clips[j].Time
		}
		return clips[i].Folder < clips[j].Folder
	})
	return clips, nil
}

// HasPillars reports whether clip contains left/right pillar cameras.
func (c Clip) HasPillars() bool {
	for _, v := range c.Videos {
		if strings.HasSuffix(v.Camera, "_pillar") {
			return true
		}
	}
	return false
}

// PrimaryVideo returns the front camera if present, else the first video.
func (c Clip) PrimaryVideo() *Video {
	for i := range c.Videos {
		if c.Videos[i].Camera == "front" {
			return &c.Videos[i]
		}
	}
	if len(c.Videos) > 0 {
		return &c.Videos[0]
	}
	return nil
}

// CameraSlots selects up to 4 synchronized camera slots (front, back, left, right).
func CameraSlots(clip *Clip, usePillars bool) [4]CameraSlot {
	defaults := [4]string{"前方", "后方", "左侧", "右侧"}
	var result [4]CameraSlot
	if clip == nil {
		for i := range result {
			result[i] = CameraSlot{Name: defaults[i]}
		}
		return result
	}

	slots := [4][]string{
		{"front"},
		{"back"},
		{"left_repeater", "left", "left_pillar"},
		{"right_repeater", "right", "right_pillar"},
	}
	if usePillars {
		slots[2] = []string{"left_pillar"}
		slots[3] = []string{"right_pillar"}
	}

	assigned := make(map[string]struct{}, 4)
	for i, aliases := range slots {
		var chosen *Video
		for _, alias := range aliases {
			for vi := range clip.Videos {
				v := &clip.Videos[vi]
				if v.Camera == alias {
					if _, used := assigned[v.Entry.Path]; !used {
						chosen = v
						break
					}
				}
			}
			if chosen != nil {
				break
			}
		}
		if chosen == nil && i == 0 && len(clip.Videos) == 1 {
			if _, used := assigned[clip.Videos[0].Entry.Path]; !used {
				chosen = &clip.Videos[0]
			}
		}
		if chosen != nil {
			assigned[chosen.Entry.Path] = struct{}{}
			name := CameraNames[chosen.Camera]
			if name == "" {
				name = chosen.Camera
			}
			result[i] = CameraSlot{Name: name, Camera: chosen.Camera, Video: chosen}
		} else {
			result[i] = CameraSlot{Name: defaults[i]}
		}
	}
	return result
}

// FormatVideoTime formats seconds as MM:SS or H:MM:SS.
func FormatVideoTime(seconds float64) string {
	if seconds < 0 || seconds != seconds {
		return "00:00"
	}
	total := int(seconds)
	hours := total / 3600
	minutes := (total / 60) % 60
	rem := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, rem)
	}
	return fmt.Sprintf("%02d:%02d", minutes, rem)
}

// FormatSize formats a byte size as human-readable text.
func FormatSize(size int64) string {
	if size < 0 {
		return "未知大小"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	val := float64(size)
	unit := 0
	for val >= 1024 && unit < len(units)-1 {
		val /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", val, units[unit])
	}
	return fmt.Sprintf("%.1f %s", val, units[unit])
}
