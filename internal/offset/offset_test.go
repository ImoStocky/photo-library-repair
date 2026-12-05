package offset

import (
	"testing"
	"time"
)

func TestOffsetShiftsWallKeepsZone(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
rules:
  - name: camera-fast
    match: { camera: "Canon*" }
    action: offset
    by: -2h
`))
	if err != nil {
		t.Fatal(err)
	}
	s := Subject{
		Camera:      "Canon EOS R5",
		ExifCapture: "2024:05:01 14:30:00",
		ExifOffset:  "+02:00",
	}
	r := rs.Effective(s)
	if !r.Changed || r.Wall != "2024:05:01 12:30:00" || r.Offset != "+02:00" {
		t.Fatalf("got %+v", r)
	}
	// Idempotent: applying to the raw subject again yields the same result.
	r2 := rs.Effective(s)
	if r2.Wall != r.Wall || r2.Offset != r.Offset {
		t.Fatalf("not idempotent: %+v vs %+v", r, r2)
	}
}

func TestTimezoneRewritesZoneOnly(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
rules:
  - name: tokyo
    match: { source: "*japan*" }
    action: timezone
    zone: "+09:00"
`))
	if err != nil {
		t.Fatal(err)
	}
	s := Subject{
		Source:      "/Volumes/sdcard-japan",
		ExifCapture: "2024:05:01 12:30:00",
		ExifOffset:  "Z",
	}
	r := rs.Effective(s)
	if !r.Changed || r.Wall != "2024:05:01 12:30:00" || r.Offset != "+09:00" {
		t.Fatalf("got %+v", r)
	}
}

func TestEmptyCaptureSkipped(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
rules:
  - name: all
    action: offset
    by: +1h
`))
	if err != nil {
		t.Fatal(err)
	}
	r := rs.Effective(Subject{ExifOffset: "Z"})
	if r.Changed || r.Wall != "" {
		t.Fatalf("got %+v", r)
	}
}

func TestParseByAndZone(t *testing.T) {
	d, err := ParseBy("+2h30m")
	if err != nil || d != 2*time.Hour+30*time.Minute {
		t.Fatalf("by: %v %v", d, err)
	}
	z, err := FormatZone("-0800")
	if err != nil || z != "-08:00" {
		t.Fatalf("zone: %q %v", z, err)
	}
}

func TestRejectBadRules(t *testing.T) {
	if _, err := LoadBytes([]byte(`
version: 1
rules:
  - name: bad
    action: offset
`)); err == nil {
		t.Fatal("expected error for missing by")
	}
	if _, err := LoadBytes([]byte(`
version: 1
rules:
  - name: bad
    action: timezone
    zone: "+09:00"
    by: +1h
`)); err == nil {
		t.Fatal("expected error for by on timezone")
	}
}
