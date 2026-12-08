package offset

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Effective returns the capture view after the first matching rule.
// Empty ExifCapture is left unchanged (no invented times). Applying the
// same Ruleset twice to the same Subject yields the same Result.
func (rs *Ruleset) Effective(s Subject) Result {
	out := Result{Wall: s.ExifCapture, Offset: s.ExifOffset}
	if rs == nil || s.ExifCapture == "" {
		return out
	}
	for _, r := range rs.Rules {
		if !r.Match(s) {
			continue
		}
		switch r.Action {
		case ActionOffset:
			wall, ok := shiftWall(s.ExifCapture, s.ExifOffset, r.By)
			if !ok {
				return out
			}
			return Result{
				Wall:    wall,
				Offset:  s.ExifOffset,
				Changed: wall != s.ExifCapture,
				Rule:    r.Name,
				Action:  r.Action,
			}
		case ActionTimezone:
			return Result{
				Wall:    s.ExifCapture,
				Offset:  r.Zone,
				Changed: r.Zone != s.ExifOffset,
				Rule:    r.Name,
				Action:  r.Action,
			}
		}
	}
	return out
}

// ApplyStoreFields returns effective wall/offset for a scanned image row.
// sourcePath is the images' source directory (for match.source).
func (rs *Ruleset) ApplyStoreFields(name, relPath, sourcePath, camera, capture, zone string) (wall, offset string) {
	r := rs.Effective(Subject{
		Name:        name,
		RelPath:     relPath,
		Source:      sourcePath,
		Camera:      camera,
		ExifCapture: capture,
		ExifOffset:  zone,
	})
	return r.Wall, r.Offset
}

// EffectiveCapture is the plan-facing transform: wall, zone, unix instant.
// ok is false when there is no parsable capture (empty raw capture, or
// unparseable wall after rules). Rules never invent a capture from nothing.
func (rs *Ruleset) EffectiveCapture(s Subject) (wall, zone string, instant int64, ok bool) {
	r := rs.Effective(s)
	if r.Wall == "" {
		return "", r.Offset, 0, false
	}
	t, parsed := parseCapture(r.Wall, r.Offset)
	if !parsed {
		return r.Wall, r.Offset, 0, false
	}
	return r.Wall, r.Offset, t.Unix(), true
}

func shiftWall(wall, zone string, by time.Duration) (string, bool) {
	instant, ok := parseCapture(wall, zone)
	if !ok {
		return "", false
	}
	shifted := instant.Add(by)
	return formatWall(shifted, zone), true
}

// parseCapture mirrors group.parseCapture: wall + zone → UTC instant.
func parseCapture(wall, offset string) (time.Time, bool) {
	t, err := time.Parse("2006:01:02 15:04:05", strings.TrimSpace(wall))
	if err != nil {
		return time.Time{}, false
	}
	t = t.UTC()
	if offset == "" || offset == "Z" {
		return t, true
	}
	sign := 1
	if offset[0] == '-' {
		sign = -1
	}
	body := strings.ReplaceAll(offset[1:], ":", "")
	if len(body) == 2 {
		body += "00"
	}
	if len(body) != 4 {
		return time.Time{}, false
	}
	hh, err1 := strconv.Atoi(body[:2])
	mm, err2 := strconv.Atoi(body[2:])
	if err1 != nil || err2 != nil || hh > 14 || mm > 59 {
		return time.Time{}, false
	}
	return t.Add(-time.Duration(sign*(hh*3600+mm*60)) * time.Second), true
}

// formatWall renders UTC instant as an EXIF wall clock in the given zone.
func formatWall(instant time.Time, offset string) string {
	sec := zoneSeconds(offset)
	local := instant.Add(time.Duration(sec) * time.Second)
	return local.UTC().Format("2006:01:02 15:04:05")
}

func zoneSeconds(offset string) int {
	offset = strings.TrimSpace(offset)
	if offset == "" || offset == "Z" {
		return 0
	}
	sign := 1
	if offset[0] == '-' {
		sign = -1
	}
	body := strings.ReplaceAll(offset[1:], ":", "")
	if len(body) == 2 {
		body += "00"
	}
	if len(body) != 4 {
		return 0
	}
	hh, err1 := strconv.Atoi(body[:2])
	mm, err2 := strconv.Atoi(body[2:])
	if err1 != nil || err2 != nil {
		return 0
	}
	return sign * (hh*3600 + mm*60)
}

// FormatZone is exported for tests/diagnostics.
func FormatZone(z string) (string, error) {
	return normalizeZone(z)
}

// ParseBy is exported for tests.
func ParseBy(s string) (time.Duration, error) {
	return parseBy(s)
}

// Must document unused export helper for clear errors in explain output.
func (r Result) String() string {
	if !r.Changed {
		return fmt.Sprintf("unchanged %q %q", r.Wall, r.Offset)
	}
	return fmt.Sprintf("%s/%s -> %q %q", r.Action, r.Rule, r.Wall, r.Offset)
}
