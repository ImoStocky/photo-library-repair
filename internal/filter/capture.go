package filter

import (
	"fmt"
	"strings"
	"time"
)

var exifWallLayouts = []string{
	"2006:01:02 15:04:05",
	"2006-01-02 15:04:05",
	"2006:01:02 15:04:05.000",
	"2006-01-02 15:04:05.000",
}

// CaptureTime returns the image's capture instant from EXIF, if present.
// Prefers DateTimeOriginal (+ OffsetTimeOriginal); falls back to DateTime.
// Missing or unparsable values yield ok=false (no invented times).
func CaptureTime(info *ImageInfo) (time.Time, bool) {
	if info == nil {
		return time.Time{}, false
	}
	dto, ok := info.EXIF("DateTimeOriginal")
	offset, _ := info.EXIF("OffsetTimeOriginal")
	if !ok || strings.TrimSpace(dto) == "" {
		dto, ok = info.EXIF("DateTime")
		offset, _ = info.EXIF("OffsetTime")
	}
	if !ok || strings.TrimSpace(dto) == "" {
		return time.Time{}, false
	}
	return parseExifDateTime(strings.TrimSpace(dto), strings.TrimSpace(offset))
}

func parseExifDateTime(dto, offset string) (time.Time, bool) {
	loc := time.UTC
	if sec, ok := parseOffsetSeconds(offset); ok {
		loc = time.FixedZone("exif", sec)
	}
	for _, layout := range exifWallLayouts {
		if t, err := time.ParseInLocation(layout, dto, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseOffsetSeconds(offset string) (int, bool) {
	if offset == "" || strings.EqualFold(offset, "Z") {
		return 0, true
	}
	sign := 1
	switch offset[0] {
	case '+':
		offset = offset[1:]
	case '-':
		sign = -1
		offset = offset[1:]
	}
	var h, m int
	switch {
	case len(offset) == 5 && offset[2] == ':':
		if _, err := fmt.Sscanf(offset, "%d:%d", &h, &m); err != nil {
			return 0, false
		}
	case len(offset) == 4:
		if _, err := fmt.Sscanf(offset, "%02d%02d", &h, &m); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return sign * (h*3600 + m*60), true
}
