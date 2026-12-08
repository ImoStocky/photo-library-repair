package group

import (
	"testing"

	"photo-library-repair/internal/offset"
)

// Skewed camera clocks that fall outside --same-image-window stop the
// dual-camera EXIF veto; applying non-persistent offset rules realigns
// instants so identity splits the pair again (same picture, two cameras).
func TestExifFirstSkewedClockOffsetRestoresWindowVeto(t *testing.T) {
	block, grad := mustHash(16), mustHash(18)
	look := mapLookup{
		"s1:blockhash:16": block, "s1:double-gradient:16": grad,
		"s2:blockhash:16": block, "s2:double-gradient:16": grad,
	}
	a := exifImg("a", "s1", "2024:05:01 12:00:00", "+02:00")
	a.ExifCamera = "Canon Canon EOS"
	b := exifImg("b", "s2", "2024:05:01 14:00:00", "+02:00") // Nikon clock +2h
	b.ExifCamera = "Nikon Nikon Z6"

	ef := ExifFirst{Lookup: look}
	parts, err := ef.Refine([]Image{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("raw skew beyond window must not veto: got %d parts", len(parts))
	}

	rs, err := offset.LoadBytes([]byte(`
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
	wall, zone, _, ok := rs.EffectiveCapture(offset.Subject{
		Camera: b.ExifCamera, ExifCapture: b.ExifCapture, ExifOffset: b.ExifOffset,
	})
	if !ok {
		t.Fatal("offset must yield capture")
	}
	b.ExifCapture, b.ExifOffset = wall, zone

	parts, err = ef.Refine([]Image{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 {
		t.Fatalf("after offset, same-instant dual-camera pair must split: %v", parts)
	}
}
