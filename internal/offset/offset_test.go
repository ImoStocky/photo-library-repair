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

func TestEffectiveCaptureInstant(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
rules:
  - name: fast
    match: { camera: "Canon*" }
    action: offset
    by: -2h
`))
	if err != nil {
		t.Fatal(err)
	}
	wall, zone, instant, ok := rs.EffectiveCapture(Subject{
		Camera:      "Canon EOS R5",
		ExifCapture: "2024:05:01 14:30:00",
		ExifOffset:  "+02:00",
	})
	if !ok || wall != "2024:05:01 12:30:00" || zone != "+02:00" {
		t.Fatalf("wall=%q zone=%q ok=%v", wall, zone, ok)
	}
	// 12:30 +02:00 → 10:30 UTC
	want := time.Date(2024, 5, 1, 10, 30, 0, 0, time.UTC).Unix()
	if instant != want {
		t.Fatalf("instant=%d want %d", instant, want)
	}
	_, _, _, ok = rs.EffectiveCapture(Subject{Camera: "Canon EOS R5"})
	if ok {
		t.Fatal("empty capture must not invent an instant")
	}
}

// TestSkewedClockAlignsIdentityWindow shows a +2h camera clock making two
// near-duplicates look hours apart; after offset -2h their instants fall
// inside the same-image window (and a dual-camera pair then correctly vetoes).
func TestSkewedClockAlignsIdentityWindow(t *testing.T) {
	rs, err := LoadBytes([]byte(`
version: 1
rules:
  - name: nikon-fast
    match: { camera: "Nikon*" }
    action: offset
    by: -2h
`))
	if err != nil {
		t.Fatal(err)
	}
	rawA := Subject{
		Camera: "Canon Canon EOS", ExifCapture: "2024:05:01 12:00:00", ExifOffset: "+02:00",
	}
	rawB := Subject{
		Camera: "Nikon Nikon Z6", ExifCapture: "2024:05:01 14:00:00", ExifOffset: "+02:00",
	}
	_, _, ia, oka := (*Ruleset)(nil).EffectiveCapture(rawA)
	_, _, ib, okb := (*Ruleset)(nil).EffectiveCapture(rawB)
	if !oka || !okb {
		t.Fatal("raw captures must parse")
	}
	const win = int64(1) // 1s same-image window
	if d := abs64(ia - ib); d <= win {
		t.Fatalf("skewed raw clocks unexpectedly within window: d=%d", d)
	}
	if d := abs64(ia - ib); d != 2*3600 {
		t.Fatalf("raw skew d=%d want 7200", d)
	}

	_, _, ia2, oka2 := rs.EffectiveCapture(rawA)
	_, _, ib2, okb2 := rs.EffectiveCapture(rawB)
	if !oka2 || !okb2 {
		t.Fatal("effective captures must parse")
	}
	if ia2 != ia {
		t.Fatalf("Canon must be unchanged: %d vs %d", ia2, ia)
	}
	if d := abs64(ia2 - ib2); d > win {
		t.Fatalf("after offset, instants must align within window: d=%d ia=%d ib=%d", d, ia2, ib2)
	}
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
